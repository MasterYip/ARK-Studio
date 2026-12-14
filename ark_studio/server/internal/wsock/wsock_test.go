// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package wsock

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// clientFrame builds a masked client frame.
func clientFrame(fin bool, op byte, data []byte) []byte {
	b := []byte{op}
	if fin {
		b[0] |= 0x80
	}
	switch n := len(data); {
	case n < 126:
		b = append(b, 0x80|byte(n))
	case n <= 0xFFFF:
		b = append(b, 0x80|126, byte(n>>8), byte(n))
	default:
		b = append(b, 0x80|127)
		b = binary.BigEndian.AppendUint64(b, uint64(n))
	}
	mask := []byte{1, 2, 3, 4}
	b = append(b, mask...)
	for i, c := range data {
		b = append(b, c^mask[i&3])
	}
	return b
}

func readServerFrame(t *testing.T, r *bufio.Reader) (byte, []byte) {
	t.Helper()
	var h [2]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		t.Fatal(err)
	}
	if h[1]&0x80 != 0 {
		t.Fatal("server frames must not be masked")
	}
	n := int(h[1] & 0x7F)
	if n == 126 {
		var b [2]byte
		io.ReadFull(r, b[:])
		n = int(binary.BigEndian.Uint16(b[:]))
	} else if n == 127 {
		var b [8]byte
		io.ReadFull(r, b[:])
		n = int(binary.BigEndian.Uint64(b[:]))
	}
	data := make([]byte, n)
	io.ReadFull(r, data)
	return h[0] & 0x0F, data
}

func dial(t *testing.T, url string) (net.Conn, *bufio.Reader) {
	t.Helper()
	nc, err := net.Dial("tcp", strings.TrimPrefix(url, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nc.Close() })
	key := "dGhlIHNhbXBsZSBub25jZQ=="
	io.WriteString(nc, "GET /ws HTTP/1.1\r\nHost: x\r\nUpgrade: websocket\r\nConnection: keep-alive, Upgrade\r\n"+
		"Sec-WebSocket-Key: "+key+"\r\nSec-WebSocket-Version: 13\r\n\r\n")
	r := bufio.NewReader(nc)
	resp, err := http.ReadResponse(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 101 || resp.Header.Get("Sec-WebSocket-Accept") != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Fatalf("handshake %d %v", resp.StatusCode, resp.Header)
	}
	return nc, r
}

func TestEchoFragmentsPingClose(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := Accept(w, r)
		if err != nil {
			return
		}
		c.MaxSize = 1000
		for {
			op, data, err := c.ReadMessage()
			if err != nil {
				return
			}
			if err := c.WriteMessage(op, data); err != nil {
				return
			}
		}
	}))
	defer srv.Close()
	nc, r := dial(t, srv.URL)
	nc.SetDeadline(time.Now().Add(10 * time.Second))

	nc.Write(clientFrame(true, OpBinary, []byte{0, 1, 2, 0xff}))
	if op, data := readServerFrame(t, r); op != OpBinary || !bytes.Equal(data, []byte{0, 1, 2, 0xff}) {
		t.Fatalf("binary echo %d %v", op, data)
	}
	// A fragmented text message with a ping in between.
	nc.Write(clientFrame(false, OpText, []byte("hel")))
	nc.Write(clientFrame(true, opPing, []byte("p")))
	nc.Write(clientFrame(true, opCont, []byte("lo")))
	if op, data := readServerFrame(t, r); op != opPong || string(data) != "p" {
		t.Fatalf("pong %d %q", op, data)
	}
	if op, data := readServerFrame(t, r); op != OpText || string(data) != "hello" {
		t.Fatalf("text echo %d %q", op, data)
	}
	big := bytes.Repeat([]byte("x"), 500)
	nc.Write(clientFrame(true, OpBinary, big))
	if _, data := readServerFrame(t, r); !bytes.Equal(data, big) {
		t.Fatal("126-length echo")
	}
	// Too big: closed with 1009.
	nc.Write(clientFrame(true, OpBinary, bytes.Repeat([]byte("x"), 2000)))
	if op, data := readServerFrame(t, r); op != opClose || binary.BigEndian.Uint16(data) != CloseTooBig {
		t.Fatalf("too big: %d %v", op, data)
	}
}

func TestRejectsUnmaskedAndPlainGET(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := Accept(w, r)
		if err != nil {
			return
		}
		c.ReadMessage()
	}))
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/ws")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUpgradeRequired {
		t.Fatalf("plain GET: %d", resp.StatusCode)
	}
	nc, r := dial(t, srv.URL)
	nc.SetDeadline(time.Now().Add(10 * time.Second))
	nc.Write([]byte{0x82, 0x01, 'x'}) // unmasked
	if op, data := readServerFrame(t, r); op != opClose || binary.BigEndian.Uint16(data) != CloseProtocol {
		t.Fatalf("unmasked: %d %v", op, data)
	}
}

func TestReadTimeoutRenewedByPongAndExpiresOnSilence(t *testing.T) {
	// 1. Pongs invoke SetPongHandler and renew ReadTimeout past the initial deadline.
	var pongCount atomic.Int32
	gotMsg := make(chan string, 1)
	readErrCh := make(chan error, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := Accept(w, r)
		if err != nil {
			return
		}
		defer c.Close(CloseNormal, "") //nolint:errcheck
		c.SetReadTimeout(120 * time.Millisecond)
		c.SetPongHandler(func() {
			pongCount.Add(1)
			c.TouchReadDeadline()
		})
		op, data, err := c.ReadMessage()
		if err != nil {
			readErrCh <- err
			return
		}
		if op == OpText {
			gotMsg <- string(data)
		}
	}))
	defer srv.Close()

	nc, _ := dial(t, srv.URL)
	for i := 0; i < 6; i++ {
		time.Sleep(45 * time.Millisecond)
		if _, err := nc.Write(clientFrame(true, opPong, nil)); err != nil {
			t.Fatalf("write pong %d: %v", i, err)
		}
	}
	if _, err := nc.Write(clientFrame(true, OpText, []byte("still-alive"))); err != nil {
		t.Fatalf("write text: %v", err)
	}
	select {
	case msg := <-gotMsg:
		if msg != "still-alive" {
			t.Fatalf("unexpected message %q", msg)
		}
	case err := <-readErrCh:
		t.Fatalf("ReadMessage failed despite pongs: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for message")
	}
	if got := pongCount.Load(); got < 4 {
		t.Fatalf("expected pong handler invoked >=4 times, got %d", got)
	}

	// 2. Silent peer hits ReadTimeout promptly.
	timeoutErrCh := make(chan error, 1)
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := Accept(w, r)
		if err != nil {
			return
		}
		defer c.Close(CloseNormal, "") //nolint:errcheck
		c.SetReadTimeout(100 * time.Millisecond)
		_, _, err = c.ReadMessage()
		timeoutErrCh <- err
	}))
	defer srv2.Close()

	nc2, _ := dial(t, srv2.URL)
	defer nc2.Close()
	select {
	case err := <-timeoutErrCh:
		if err == nil {
			t.Fatal("expected read timeout error from silent peer, got nil")
		}
		var netErr net.Error
		if !errors.As(err, &netErr) || !netErr.Timeout() {
			t.Fatalf("expected timeout net.Error, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("silent peer did not hit ReadTimeout")
	}
}
