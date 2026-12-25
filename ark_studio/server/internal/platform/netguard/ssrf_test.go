// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package netguard

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestValidateOutboundURLBlocksSSRFTargets(t *testing.T) {
	ctx := context.Background()
	blocked := []string{
		"",
		"http://example.com/hook",            // plain HTTP forbidden
		"https://user:pass@example.com/hook", // embedded creds forbidden
		"https://127.0.0.1/hook",             // loopback IPv4
		"https://[::1]/hook",                 // loopback IPv6
		"https://localhost/hook",             // localhost hostname
		"https://169.254.169.254/latest/meta-data/",        // AWS/GCP metadata
		"https://100.100.100.200/latest/meta-data/",        // Alibaba metadata
		"https://[fd00:ec2::254]/latest/meta-data/",        // AWS IPv6 metadata
		"https://metadata.google.internal/computeMetadata", // GCP metadata hostname
		"https://10.0.0.5/internal",                        // RFC1918
		"https://172.16.0.10/internal",                     // RFC1918
		"https://192.168.1.1/admin",                        // RFC1918
		"https://100.64.0.1/cgnat",                         // CGNAT
		"https://0.0.0.0/zero",                             // unspecified
		"https://203.0.113.10/rfc5737",                     // RFC 5737 TEST-NET-3
		"https://[::ffff:127.0.0.1]/mapped-loopback",       // IPv4-mapped IPv6 loopback
		"https://[::ffff:169.254.169.254]/mapped-metadata", // IPv4-mapped IPv6 metadata
	}
	for _, raw := range blocked {
		_, _, err := ValidateOutboundURL(ctx, raw, Options{})
		if err == nil || !errors.Is(err, ErrSSRFBlocked) {
			t.Errorf("ValidateOutboundURL(%q) = %v, want ErrSSRFBlocked", raw, err)
		}
	}

	// DNS rebinding to private IP must also be rejected.
	_, _, err := ValidateOutboundURL(ctx, "https://hooks.example.org/cb", Options{
		LookupIP: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("10.1.2.3")}, nil
		},
	})
	if !errors.Is(err, ErrSSRFBlocked) {
		t.Fatalf("DNS resolving to private IP should be blocked, got %v", err)
	}

	// Public HTTPS target passes cleanly.
	pubAddr := netip.AddrFrom4([4]byte{93, 184, 216, 34})
	_, addrs, err := ValidateOutboundURL(ctx, "https://hooks.example.org/cb", Options{
		LookupIP: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{pubAddr}, nil
		},
	})
	if err != nil || len(addrs) != 1 || addrs[0] != pubAddr {
		t.Fatalf("valid public target failed: addrs=%v err=%v", addrs, err)
	}
}

func TestSafeHTTPClientBlocksRedirectsAndLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data", http.StatusFound)
	}))
	defer srv.Close()

	// Strict client blocks loopback server on dial.
	strict := SafeHTTPClient(2*time.Second, Options{})
	if _, err := strict.Get(srv.URL); err == nil {
		t.Fatal("strict SafeHTTPClient must block loopback dial")
	}

	// Even when AllowLoopback is enabled for local tests, redirects are refused.
	local := SafeHTTPClient(2*time.Second, Options{AllowHTTP: true, AllowLoopback: true})
	if _, err := local.Get(srv.URL); err == nil || !errors.Is(err, ErrSSRFBlocked) {
		t.Fatalf("SafeHTTPClient must block redirects, got %v", err)
	}
}
