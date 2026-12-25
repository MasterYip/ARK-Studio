// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

// Package netguard provides strict SSRF protection for outbound webhook and
// integration HTTP requests (T-0762). Unlike local model-relay probes, it
// blocks loopback, RFC1918/ULA private ranges, CGNAT, cloud metadata,
// link-local, multicast, unspecified addresses, proxy bypasses, and redirects.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// Options controls URL validation rules.
type Options struct {
	// AllowHTTP permits plain http:// (default false: https:// only).
	AllowHTTP bool
	// AllowLoopback permits 127.0.0.0/8 and ::1 (STRICTLY for controlled unit tests).
	AllowLoopback bool
	// LookupIP overrides DNS lookup in tests.
	LookupIP func(ctx context.Context, host string) ([]netip.Addr, error)
}

var (
	prefixCGNAT           = netip.MustParsePrefix("100.64.0.0/10")
	prefixAlibabaMD       = netip.MustParsePrefix("100.100.100.200/32")
	prefixIETFProto       = netip.MustParsePrefix("192.0.0.0/24")
	prefixBenchmark       = netip.MustParsePrefix("198.18.0.0/15")
	prefixAWSMDv6         = netip.MustParsePrefix("fd00:ec2::254/128")
	prefixDocumentationV4 = []netip.Prefix{
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
	}
)

// ErrSSRFBlocked indicates an outbound target was rejected by SSRF policy.
var ErrSSRFBlocked = errors.New("outbound target blocked by SSRF policy")

// IsBlockedAddr reports whether addr is non-public or sensitive (loopback,
// private, link-local, metadata, CGNAT, multicast, unspecified, or non-global).
func IsBlockedAddr(addr netip.Addr, allowLoopback bool) bool {
	if !addr.IsValid() {
		return true
	}
	a := addr.Unmap()
	if a.IsLoopback() {
		return !allowLoopback
	}
	if a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() ||
		a.IsMulticast() || a.IsUnspecified() || a.IsInterfaceLocalMulticast() || !a.IsGlobalUnicast() {
		return true
	}
	if prefixCGNAT.Contains(a) || prefixAlibabaMD.Contains(a) || prefixIETFProto.Contains(a) ||
		prefixBenchmark.Contains(a) || prefixAWSMDv6.Contains(a) {
		return true
	}
	for _, doc := range prefixDocumentationV4 {
		if doc.Contains(a) {
			return true
		}
	}
	return false
}

// ValidateOutboundURL parses and validates rawURL against SSRF rules without
// issuing a network request (performs static checks + DNS check when not an IP).
func ValidateOutboundURL(ctx context.Context, rawURL string, opts Options) (*url.URL, []netip.Addr, error) {
	raw := strings.TrimSpace(rawURL)
	if raw == "" {
		return nil, nil, fmt.Errorf("%w: empty URL", ErrSSRFBlocked)
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return nil, nil, fmt.Errorf("%w: control characters in URL", ErrSSRFBlocked)
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: invalid URL: %v", ErrSSRFBlocked, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && !(opts.AllowHTTP && scheme == "http") {
		return nil, nil, fmt.Errorf("%w: only https URLs are permitted", ErrSSRFBlocked)
	}
	if u.User != nil {
		return nil, nil, fmt.Errorf("%w: embedded credentials are not permitted", ErrSSRFBlocked)
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return nil, nil, fmt.Errorf("%w: missing host", ErrSSRFBlocked)
	}
	lowHost := strings.ToLower(strings.TrimSuffix(host, "."))
	if !opts.AllowLoopback && (lowHost == "localhost" || strings.HasSuffix(lowHost, ".localhost") ||
		strings.HasSuffix(lowHost, ".local") || strings.HasSuffix(lowHost, ".internal") ||
		lowHost == "metadata.google.internal") {
		return nil, nil, fmt.Errorf("%w: host %q is not public", ErrSSRFBlocked, host)
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if IsBlockedAddr(ip, opts.AllowLoopback) {
			return nil, nil, fmt.Errorf("%w: IP %s is not public", ErrSSRFBlocked, ip.String())
		}
		return u, []netip.Addr{ip.Unmap()}, nil
	}
	addrs, err := resolveAddrs(ctx, host, opts.LookupIP)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: DNS resolution failed for %q: %v", ErrSSRFBlocked, host, err)
	}
	if len(addrs) == 0 {
		return nil, nil, fmt.Errorf("%w: no IP addresses resolved for %q", ErrSSRFBlocked, host)
	}
	valid := make([]netip.Addr, 0, len(addrs))
	for _, a := range addrs {
		if IsBlockedAddr(a, opts.AllowLoopback) {
			return nil, nil, fmt.Errorf("%w: resolved IP %s for %q is blocked", ErrSSRFBlocked, a.String(), host)
		}
		valid = append(valid, a.Unmap())
	}
	return u, valid, nil
}

func resolveAddrs(ctx context.Context, host string, custom func(context.Context, string) ([]netip.Addr, error)) ([]netip.Addr, error) {
	if custom != nil {
		return custom(ctx, host)
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	return ips, nil
}

// SafeHTTPClient returns an *http.Client that enforces strict SSRF validation on
// dial (pinning the validated IP to prevent DNS rebinding), disables environment
// proxies, and refuses HTTP redirects.
func SafeHTTPClient(timeout time.Duration, opts Options) *http.Client {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	dialer := &net.Dialer{Timeout: timeout, KeepAlive: 15 * time.Second}
	tr := &http.Transport{
		Proxy:               nil, // never allow HTTP_PROXY/HTTPS_PROXY to bypass SSRF dial checks
		TLSHandshakeTimeout: timeout,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, fmt.Errorf("%w: invalid address %q", ErrSSRFBlocked, address)
			}
			var addrs []netip.Addr
			if ip, err := netip.ParseAddr(host); err == nil {
				if IsBlockedAddr(ip, opts.AllowLoopback) {
					return nil, fmt.Errorf("%w: IP %s is blocked", ErrSSRFBlocked, ip.String())
				}
				addrs = []netip.Addr{ip.Unmap()}
			} else {
				resolved, err := resolveAddrs(ctx, host, opts.LookupIP)
				if err != nil {
					return nil, fmt.Errorf("%w: lookup %q: %v", ErrSSRFBlocked, host, err)
				}
				for _, a := range resolved {
					if IsBlockedAddr(a, opts.AllowLoopback) {
						return nil, fmt.Errorf("%w: resolved IP %s for %q is blocked", ErrSSRFBlocked, a.String(), host)
					}
					addrs = append(addrs, a.Unmap())
				}
			}
			if len(addrs) == 0 {
				return nil, fmt.Errorf("%w: no public IP for %q", ErrSSRFBlocked, host)
			}
			var lastErr error
			for _, a := range addrs {
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(a.String(), port))
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			return nil, lastErr
		},
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return fmt.Errorf("%w: HTTP redirects are disabled for webhook deliveries", ErrSSRFBlocked)
		},
	}
}
