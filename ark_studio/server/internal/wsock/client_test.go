// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package wsock

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDialAndAcceptOverHTTPS(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer arka_test_secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		conn, err := Accept(w, r)
		if err != nil {
			return
		}
		defer conn.Close(CloseNormal, "done") //nolint:errcheck
		for {
			op, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if err := conn.WriteMessage(op, append([]byte("echo:"), data...)); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	wsURL := "wss" + strings.TrimPrefix(srv.URL, "https") + "/api/agent/v1/workers/ws"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Rejected without token
	if _, err := Dial(ctx, wsURL, &DialOptions{TLSConfig: &tls.Config{InsecureSkipVerify: true}}); err == nil {
		t.Fatal("expected 401 without bearer token")
	}

	hdr := map[string]string{"Authorization": "Bearer arka_test_secret"}
	client, err := Dial(ctx, wsURL, &DialOptions{
		Headers:   hdr,
		TLSConfig: &tls.Config{InsecureSkipVerify: true},
		MaxSize:   4 << 20,
	})
	if err != nil {
		t.Fatalf("Dial failed: %v", err)
	}
	defer client.Close(CloseNormal, "bye") //nolint:errcheck

	if err := client.WriteMessage(OpText, []byte("hello-https-wss")); err != nil {
		t.Fatalf("WriteMessage failed: %v", err)
	}
	op, got, err := client.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage failed: %v", err)
	}
	if op != OpText || string(got) != "echo:hello-https-wss" {
		t.Fatalf("unexpected reply: op=%d data=%q", op, string(got))
	}

	// Binary roundtrip (> 65536 bytes to cover 64-bit/16-bit length encoding + masking)
	big := make([]byte, 70000)
	for i := range big {
		big[i] = byte(i % 251)
	}
	if err := client.WriteMessage(OpBinary, big); err != nil {
		t.Fatalf("WriteMessage big failed: %v", err)
	}
	op, got, err = client.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage big failed: %v", err)
	}
	if op != OpBinary || len(got) != len(big)+5 {
		t.Fatalf("unexpected big reply: op=%d len=%d", op, len(got))
	}
}
