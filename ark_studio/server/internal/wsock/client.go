// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package wsock

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DialOptions configures a client WebSocket connection (ws:// or wss://).
type DialOptions struct {
	Headers   map[string]string
	TLSConfig *tls.Config
	MaxSize   int
	WriteTTL  time.Duration
}

// Dial connects to rawURL (ws://, wss://, http://, or https://) over TCP/TLS
// (honoring HTTP_PROXY/HTTPS_PROXY via http.ProxyFromEnvironment) and performs
// an RFC 6455 WebSocket client handshake.
func Dial(ctx context.Context, rawURL string, opts *DialOptions) (*Conn, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("wsock dial: invalid url: %w", err)
	}
	useTLS := false
	switch strings.ToLower(u.Scheme) {
	case "wss", "https":
		useTLS = true
	case "ws", "http":
		useTLS = false
	default:
		return nil, fmt.Errorf("wsock dial: unsupported scheme %q", u.Scheme)
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		if useTLS {
			port = "443"
		} else {
			port = "80"
		}
	}
	targetAddr := net.JoinHostPort(host, port)

	nc, err := dialTransport(ctx, u, targetAddr, host, useTLS, opts)
	if err != nil {
		return nil, err
	}

	var keyBytes [16]byte
	if _, err := rand.Read(keyBytes[:]); err != nil {
		nc.Close()
		return nil, err
	}
	secKey := base64.StdEncoding.EncodeToString(keyBytes[:])

	reqPath := u.RequestURI()
	if reqPath == "" {
		reqPath = "/"
	}
	var sb strings.Builder
	sb.WriteString("GET " + reqPath + " HTTP/1.1\r\n")
	sb.WriteString("Host: " + u.Host + "\r\n")
	sb.WriteString("Upgrade: websocket\r\n")
	sb.WriteString("Connection: Upgrade\r\n")
	sb.WriteString("Sec-WebSocket-Key: " + secKey + "\r\n")
	sb.WriteString("Sec-WebSocket-Version: 13\r\n")
	if opts != nil && opts.Headers != nil {
		for k, v := range opts.Headers {
			lk := strings.ToLower(k)
			if lk == "host" || lk == "upgrade" || lk == "connection" || lk == "sec-websocket-key" || lk == "sec-websocket-version" {
				continue
			}
			sb.WriteString(k + ": " + v + "\r\n")
		}
	}
	sb.WriteString("\r\n")

	if dl, ok := ctx.Deadline(); ok {
		nc.SetDeadline(dl) //nolint:errcheck
	} else {
		nc.SetDeadline(time.Now().Add(15 * time.Second)) //nolint:errcheck
	}
	if _, err := io.WriteString(nc, sb.String()); err != nil {
		nc.Close()
		return nil, fmt.Errorf("wsock dial: write handshake: %w", err)
	}

	br := bufio.NewReader(nc)
	dummyReq := &http.Request{Method: http.MethodGet, URL: u}
	resp, err := http.ReadResponse(br, dummyReq)
	if err != nil {
		nc.Close()
		return nil, fmt.Errorf("wsock dial: read handshake: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck
	if resp.StatusCode != http.StatusSwitchingProtocols {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		nc.Close()
		return nil, fmt.Errorf("wsock dial: unexpected HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if !strings.EqualFold(strings.TrimSpace(resp.Header.Get("Upgrade")), "websocket") ||
		resp.Header.Get("Sec-WebSocket-Accept") != AcceptKey(secKey) {
		nc.Close()
		return nil, errors.New("wsock dial: invalid websocket accept response")
	}
	nc.SetDeadline(time.Time{}) //nolint:errcheck

	maxSize := 1 << 20
	writeTTL := 30 * time.Second
	if opts != nil {
		if opts.MaxSize > 0 {
			maxSize = opts.MaxSize
		}
		if opts.WriteTTL > 0 {
			writeTTL = opts.WriteTTL
		}
	}
	return &Conn{
		nc:       nc,
		br:       br,
		isClient: true,
		MaxSize:  maxSize,
		WriteTTL: writeTTL,
	}, nil
}

func dialTransport(ctx context.Context, u *url.URL, targetAddr, host string, useTLS bool, opts *DialOptions) (net.Conn, error) {
	proxyReq := &http.Request{URL: &url.URL{
		Scheme: map[bool]string{true: "https", false: "http"}[useTLS],
		Host:   u.Host,
		Path:   u.Path,
	}}
	proxyURL, err := http.ProxyFromEnvironment(proxyReq)
	if err != nil {
		return nil, fmt.Errorf("wsock dial: proxy lookup: %w", err)
	}

	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	var nc net.Conn
	if proxyURL != nil && (proxyURL.Scheme == "http" || proxyURL.Scheme == "https") {
		proxyAddr := proxyURL.Host
		if proxyURL.Port() == "" {
			if proxyURL.Scheme == "https" {
				proxyAddr = net.JoinHostPort(proxyURL.Hostname(), "443")
			} else {
				proxyAddr = net.JoinHostPort(proxyURL.Hostname(), "80")
			}
		}
		nc, err = dialer.DialContext(ctx, "tcp", proxyAddr)
		if err != nil {
			return nil, fmt.Errorf("wsock dial: proxy connect: %w", err)
		}
		if proxyURL.Scheme == "https" {
			tc := tls.Client(nc, &tls.Config{ServerName: proxyURL.Hostname()})
			if err := tc.HandshakeContext(ctx); err != nil {
				nc.Close()
				return nil, fmt.Errorf("wsock dial: proxy tls: %w", err)
			}
			nc = tc
		}
		connectReq := "CONNECT " + targetAddr + " HTTP/1.1\r\nHost: " + targetAddr + "\r\n"
		if proxyURL.User != nil {
			cred := base64.StdEncoding.EncodeToString([]byte(proxyURL.User.String()))
			connectReq += "Proxy-Authorization: Basic " + cred + "\r\n"
		}
		connectReq += "\r\n"
		if _, err := io.WriteString(nc, connectReq); err != nil {
			nc.Close()
			return nil, fmt.Errorf("wsock dial: proxy CONNECT write: %w", err)
		}
		pbr := bufio.NewReader(nc)
		presp, err := http.ReadResponse(pbr, &http.Request{Method: http.MethodConnect})
		if err != nil {
			nc.Close()
			return nil, fmt.Errorf("wsock dial: proxy CONNECT read: %w", err)
		}
		presp.Body.Close() //nolint:errcheck
		if presp.StatusCode != http.StatusOK {
			nc.Close()
			return nil, fmt.Errorf("wsock dial: proxy CONNECT rejected: %s", presp.Status)
		}
	} else {
		nc, err = dialer.DialContext(ctx, "tcp", targetAddr)
		if err != nil {
			return nil, fmt.Errorf("wsock dial: tcp connect: %w", err)
		}
	}

	if useTLS {
		var cfg *tls.Config
		if opts != nil && opts.TLSConfig != nil {
			cfg = opts.TLSConfig.Clone()
			if cfg.ServerName == "" {
				cfg.ServerName = host
			}
		} else {
			cfg = &tls.Config{ServerName: host}
		}
		tc := tls.Client(nc, cfg)
		if err := tc.HandshakeContext(ctx); err != nil {
			nc.Close()
			return nil, fmt.Errorf("wsock dial: tls handshake: %w", err)
		}
		nc = tc
	}
	return nc, nil
}
