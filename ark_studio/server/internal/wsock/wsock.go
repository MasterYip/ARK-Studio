// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Package wsock is a small server-side WebSocket (RFC 6455) for the
// interactive terminal: text and binary messages, ping/pong and close,
// fragmented client messages, masked client frames only, a message size
// limit and write deadlines. No extensions (no compression), no subprotocols.
package wsock

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Opcodes.
const (
	OpText   = 0x1
	OpBinary = 0x2
	opCont   = 0x0
	opClose  = 0x8
	opPing   = 0x9
	opPong   = 0xA
)

// Close codes.
const (
	CloseNormal    = 1000
	CloseGoingAway = 1001
	CloseProtocol  = 1002
	CloseTooBig    = 1009
	ClosePolicy    = 1008
	CloseInternal  = 1011
)

const acceptGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// ErrClosed is returned once the connection is closed.
var ErrClosed = errors.New("websocket closed")

// IsUpgrade reports a WebSocket handshake request.
func IsUpgrade(r *http.Request) bool {
	return r.Method == http.MethodGet && headerHas(r.Header, "Connection", "upgrade") &&
		headerHas(r.Header, "Upgrade", "websocket")
}

func headerHas(h http.Header, name, token string) bool {
	for _, v := range h.Values(name) {
		for _, part := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}

// AcceptKey is the Sec-WebSocket-Accept value for key.
func AcceptKey(key string) string {
	sum := sha1.Sum([]byte(key + acceptGUID))
	return base64.StdEncoding.EncodeToString(sum[:])
}

// Conn is an accepted (server-side) or dialed (client-side) WebSocket.
type Conn struct {
	nc       net.Conn
	br       *bufio.Reader
	wmu      sync.Mutex
	closeMu  sync.Mutex
	closed   bool
	isClient bool
	MaxSize  int           // largest accepted message (default 1 MiB)
	WriteTTL time.Duration // per-write deadline (default 30 s)

	rmu         sync.Mutex
	readTimeout time.Duration
	pongHandler func()
}

// SetPongHandler registers an optional callback invoked whenever a Pong control
// frame is received during ReadMessage.
func (c *Conn) SetPongHandler(fn func()) {
	c.rmu.Lock()
	c.pongHandler = fn
	c.rmu.Unlock()
}

// SetReadTimeout configures a sliding per-frame read deadline renewed whenever
// any WebSocket frame (including Ping/Pong) is received. Pass <= 0 to disable.
func (c *Conn) SetReadTimeout(d time.Duration) {
	c.rmu.Lock()
	c.readTimeout = d
	c.rmu.Unlock()
	if d > 0 {
		c.nc.SetReadDeadline(time.Now().Add(d)) //nolint:errcheck
	} else {
		c.nc.SetReadDeadline(time.Time{}) //nolint:errcheck
	}
}

// TouchReadDeadline extends the underlying connection's read deadline by the
// configured read timeout (no-op when no read timeout is set).
func (c *Conn) TouchReadDeadline() {
	c.rmu.Lock()
	d := c.readTimeout
	c.rmu.Unlock()
	if d > 0 {
		c.nc.SetReadDeadline(time.Now().Add(d)) //nolint:errcheck
	}
}

// Accept checks the handshake and takes over the connection. It writes
// the error reply itself when the request is not a valid handshake.
func Accept(w http.ResponseWriter, r *http.Request) (*Conn, error) {
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if !IsUpgrade(r) || r.Header.Get("Sec-WebSocket-Version") != "13" || key == "" {
		w.Header().Set("Sec-WebSocket-Version", "13")
		http.Error(w, "a WebSocket handshake is required", http.StatusUpgradeRequired)
		return nil, errors.New("not a websocket handshake")
	}
	if raw, err := base64.StdEncoding.DecodeString(key); err != nil || len(raw) != 16 {
		http.Error(w, "bad Sec-WebSocket-Key", http.StatusBadRequest)
		return nil, errors.New("bad websocket key")
	}
	nc, brw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		http.Error(w, "websocket unavailable", http.StatusInternalServerError)
		return nil, err
	}
	nc.SetDeadline(time.Time{}) //nolint:errcheck // the server's deadlines are for HTTP
	reply := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + AcceptKey(key) + "\r\n\r\n"
	nc.SetWriteDeadline(time.Now().Add(10 * time.Second)) //nolint:errcheck
	if _, err := io.WriteString(nc, reply); err != nil {
		nc.Close()
		return nil, err
	}
	nc.SetWriteDeadline(time.Time{}) //nolint:errcheck
	return &Conn{nc: nc, br: brw.Reader, MaxSize: 1 << 20, WriteTTL: 30 * time.Second}, nil
}

// NewConn wraps a raw connection (tests, and clients that did their own handshake).
func NewConn(nc net.Conn) *Conn {
	return &Conn{nc: nc, br: bufio.NewReader(nc), MaxSize: 1 << 20, WriteTTL: 30 * time.Second}
}

type frame struct {
	fin    bool
	op     byte
	masked bool
	data   []byte
}

func (c *Conn) readFrame(limit int) (frame, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(c.br, hdr[:]); err != nil {
		return frame{}, err
	}
	f := frame{fin: hdr[0]&0x80 != 0, op: hdr[0] & 0x0F, masked: hdr[1]&0x80 != 0}
	if hdr[0]&0x70 != 0 {
		return f, c.fail(CloseProtocol, "reserved bits set")
	}
	n := uint64(hdr[1] & 0x7F)
	switch n {
	case 126:
		var b [2]byte
		if _, err := io.ReadFull(c.br, b[:]); err != nil {
			return f, err
		}
		n = uint64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		if _, err := io.ReadFull(c.br, b[:]); err != nil {
			return f, err
		}
		n = binary.BigEndian.Uint64(b[:])
	}
	if f.op >= 0x8 && (n > 125 || !f.fin) {
		return f, c.fail(CloseProtocol, "bad control frame")
	}
	if n > uint64(limit) {
		return f, c.fail(CloseTooBig, "message too big")
	}
	if !c.isClient && !f.masked {
		return f, c.fail(CloseProtocol, "client frames must be masked")
	}
	if c.isClient && f.masked {
		return f, c.fail(CloseProtocol, "server frames must not be masked")
	}
	var mask [4]byte
	if f.masked {
		if _, err := io.ReadFull(c.br, mask[:]); err != nil {
			return f, err
		}
	}
	f.data = make([]byte, n)
	if _, err := io.ReadFull(c.br, f.data); err != nil {
		return f, err
	}
	if f.masked {
		for i := range f.data {
			f.data[i] ^= mask[i&3]
		}
	}
	return f, nil
}

func (c *Conn) fail(code int, reason string) error {
	c.Close(code, reason) //nolint:errcheck
	return errors.New("websocket: " + reason)
}

// ReadMessage returns the next text or binary message. Pings are answered,
// a close frame is answered and ends the connection (io.EOF).
func (c *Conn) ReadMessage() (op byte, data []byte, err error) {
	var msg []byte
	var msgOp byte
	c.TouchReadDeadline()
	for {
		f, err := c.readFrame(c.MaxSize - len(msg))
		if err != nil {
			return 0, nil, err
		}
		c.TouchReadDeadline()
		switch f.op {
		case opPing:
			if err := c.write(opPong, f.data); err != nil {
				return 0, nil, err
			}
			continue
		case opPong:
			c.rmu.Lock()
			fn := c.pongHandler
			c.rmu.Unlock()
			if fn != nil {
				fn()
			}
			continue
		case opClose:
			code := CloseNormal
			if len(f.data) >= 2 {
				code = int(binary.BigEndian.Uint16(f.data))
			}
			c.Close(code, "") //nolint:errcheck
			return 0, nil, io.EOF
		case OpText, OpBinary:
			if msgOp != 0 {
				return 0, nil, c.fail(CloseProtocol, "new message inside a fragmented one")
			}
			msgOp, msg = f.op, f.data
		case opCont:
			if msgOp == 0 {
				return 0, nil, c.fail(CloseProtocol, "continuation without a message")
			}
			msg = append(msg, f.data...)
		default:
			return 0, nil, c.fail(CloseProtocol, "unknown opcode")
		}
		if f.fin {
			return msgOp, msg, nil
		}
	}
}

func (c *Conn) write(op byte, data []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.closeMu.Lock()
	closed := c.closed
	c.closeMu.Unlock()
	if closed {
		return ErrClosed
	}
	hdr := make([]byte, 0, 14)
	hdr = append(hdr, 0x80|op)
	maskBit := byte(0)
	if c.isClient {
		maskBit = 0x80
	}
	switch n := len(data); {
	case n < 126:
		hdr = append(hdr, maskBit|byte(n))
	case n <= 0xFFFF:
		hdr = append(hdr, maskBit|126, byte(n>>8), byte(n))
	default:
		hdr = append(hdr, maskBit|127)
		hdr = binary.BigEndian.AppendUint64(hdr, uint64(n))
	}
	var payload []byte
	if c.isClient {
		var mask [4]byte
		if _, err := rand.Read(mask[:]); err != nil {
			return err
		}
		hdr = append(hdr, mask[:]...)
		payload = make([]byte, len(data))
		for i := range data {
			payload[i] = data[i] ^ mask[i&3]
		}
	} else {
		payload = data
	}
	c.nc.SetWriteDeadline(time.Now().Add(c.WriteTTL)) //nolint:errcheck
	if _, err := c.nc.Write(append(hdr, payload...)); err != nil {
		return err
	}
	return nil
}

// WriteMessage sends one text or binary message.
func (c *Conn) WriteMessage(op byte, data []byte) error { return c.write(op, data) }

// Ping sends a ping (keeps proxies from closing an idle connection).
func (c *Conn) Ping() error { return c.write(opPing, nil) }

// Close sends a close frame (once) and closes the connection.
func (c *Conn) Close(code int, reason string) error {
	c.closeMu.Lock()
	if c.closed {
		c.closeMu.Unlock()
		return nil
	}
	c.closed = true
	c.closeMu.Unlock()
	if len(reason) > 120 {
		reason = reason[:120]
	}
	payload := binary.BigEndian.AppendUint16(nil, uint16(code))
	// A writer stuck on a slow client holds the lock: then just close.
	if c.wmu.TryLock() {
		body := append(payload, reason...)
		if c.isClient {
			var mask [4]byte
			rand.Read(mask[:]) //nolint:errcheck
			hdr := []byte{0x80 | opClose, 0x80 | byte(len(body)), mask[0], mask[1], mask[2], mask[3]}
			masked := make([]byte, len(body))
			for i := range body {
				masked[i] = body[i] ^ mask[i&3]
			}
			c.nc.SetWriteDeadline(time.Now().Add(2 * time.Second)) //nolint:errcheck
			c.nc.Write(append(hdr, masked...))                     //nolint:errcheck
		} else {
			hdr := []byte{0x80 | opClose, byte(len(body))}
			c.nc.SetWriteDeadline(time.Now().Add(2 * time.Second)) //nolint:errcheck
			c.nc.Write(append(hdr, body...))                       //nolint:errcheck
		}
		c.wmu.Unlock()
	}
	return c.nc.Close()
}
