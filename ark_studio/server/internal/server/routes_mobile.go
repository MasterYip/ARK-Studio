// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Mobile route registration, host/IP/LAN address discovery, and pairing connection info.

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/auth"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/mobile"
	"arkstudio/go/internal/platform/procx"
	"arkstudio/go/internal/platform/pyerr"
)

// mobilePorted are the contract routes this file answers (router.go registers them).
var mobilePorted = []PortedRoute{
	{"exact:/api/mobile/login", "POST"},
	{"exact:/api/mobile/pair", "POST"},
	{"exact:/api/mobile/pair/claim", "POST"},
	{"exact:/api/mobile/session/project", "POST"},
	{"regex:^/api/mobile/pairs/([^/]+)/revoke$", "POST"},
}

// Paired phones: mobile.connection_info, the /api/mobile/* routes and the
// device-session parts of _guard_public_auth / _guard_mobile.

var reMobileRevoke = pyRe(`^/api/mobile/pairs/([^/]+)/revoke$`, false)

// reMobilePairPermission is Go only: Settings → Mobile sets a device to
// full access as its user or read-only.
var reMobilePairPermission = pyRe(`^/api/mobile/pairs/([^/]+)/permission$`, false)

var mobileGoOnly = []PortedRoute{{`goonly:regex:^/api/mobile/pairs/([^/]+)/permission$`, "POST"},
	{"goonly:exact:" + mobileMergePath, "POST"}, {"goonly:exact:" + mobileStalePath, "POST"}}

// Go only (mobile/deviceid.go): merge one person's devices into one, and
// list or revoke devices unseen for 30 days.
const (
	mobileMergePath = "/api/mobile/pairs/merge"
	mobileStalePath = "/api/mobile/pairs/stale"
)

// clientDeviceID is the phone's device id (Go only, mobile/deviceid.go):
// the sign-in body's device_id, the X-ARK-Device header or the ark_device
// cookie (the web app and the Android WebView).
func (c *reqCtx) clientDeviceID(body *pyjson.Object) string {
	if body != nil {
		if id := pytext.Strip(strOrEmptyAny(body.Value("device_id"))); id != "" {
			return id
		}
	}
	if id := pytext.Strip(c.header("X-ARK-Device")); id != "" {
		return id
	}
	return auth.ParseCookie(c.header("Cookie"), "ark_device")
}

// ----------------------------------------------------------- addresses

type parsedV4 struct{ a, b, c, d byte }

func v4(s string) (parsedV4, bool) {
	ip := net.ParseIP(s)
	if ip == nil || ip.To4() == nil || strings.Contains(s, ":") {
		return parsedV4{}, false
	}
	x := ip.To4()
	return parsedV4{x[0], x[1], x[2], x[3]}, true
}

func (p parsedV4) in(cidr string) bool {
	_, n, _ := net.ParseCIDR(cidr)
	return n.Contains(net.IPv4(p.a, p.b, p.c, p.d))
}

// ipv4Private is ipaddress.IPv4Address.is_private (CPython 3.10 table).
func (p parsedV4) private() bool {
	for _, c := range []string{"0.0.0.0/8", "10.0.0.0/8", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
		"192.0.0.0/29", "192.0.0.170/31", "192.0.2.0/24", "192.168.0.0/16", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "255.255.255.255/32"} {
		if p.in(c) {
			return true
		}
	}
	return false
}

func (p parsedV4) loopback() bool    { return p.a == 127 }
func (p parsedV4) linkLocal() bool   { return p.in("169.254.0.0/16") }
func (p parsedV4) unspecified() bool { return p == parsedV4{} }

func outboundIPv4() string {
	conn, err := net.DialTimeout("udp4", "192.0.2.1:9", 200*time.Millisecond)
	if err != nil {
		return ""
	}
	defer conn.Close()
	host, _, _ := net.SplitHostPort(conn.LocalAddr().String())
	p, ok := v4(host)
	if !ok || p.loopback() || p.linkLocal() || p.unspecified() {
		return ""
	}
	return host
}

var ipCache struct {
	sync.Mutex
	at    time.Time
	addrs []string
}

// privateIPv4 is mobile._private_ipv4 (cached for 60 s).
func privateIPv4() []string {
	ipCache.Lock()
	defer ipCache.Unlock()
	if len(ipCache.addrs) > 0 && time.Since(ipCache.at) < 60*time.Second {
		return append([]string(nil), ipCache.addrs...)
	}
	var addrs []string
	if out := outboundIPv4(); out != "" {
		addrs = append(addrs, out)
	}
	if host, err := os.Hostname(); err == nil {
		if ips, err := net.DefaultResolver.LookupIP(context.Background(), "ip4", host); err == nil {
			for _, ip := range ips {
				s := ip.String()
				if s == "" || contains(addrs, s) {
					continue
				}
				p, ok := v4(s)
				if !ok || p.loopback() || p.linkLocal() || p.unspecified() {
					continue
				}
				if p.private() {
					addrs = append(addrs, s)
				}
			}
		}
	}
	if len(addrs) == 0 && goos == "windows" {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command",
			"(Get-NetIPAddress -AddressFamily IPv4 | Where-Object "+
				"{ $_.IPAddress -notlike '127.*' -and $_.IPAddress -notlike '169.254.*' } "+
				"| Select-Object -ExpandProperty IPAddress) -join ','")
		procx.HideWindow(cmd)
		out, _ := cmd.Output()
		cancel()
		for _, ip := range strings.Split(pytext.Strip(string(out)), ",") {
			if ip = pytext.Strip(ip); ip != "" && !contains(addrs, ip) {
				addrs = append(addrs, ip)
			}
		}
	}
	ipCache.at, ipCache.addrs = time.Now(), append([]string(nil), addrs...)
	return addrs
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

var publicIP struct {
	sync.Mutex
	at                time.Time
	ip, source, error string
}

// detectPublicIP is mobile.detect_public_ip (opt-in).
func detectPublicIP(enabled bool) *pyjson.Object {
	if !enabled {
		return pyjson.NewObject("ip", "", "source", "", "error", "", "checked", false, "enabled", false)
	}
	publicIP.Lock()
	defer publicIP.Unlock()
	ttl := 60 * time.Second
	if publicIP.ip != "" {
		ttl = 600 * time.Second
	}
	if !publicIP.at.IsZero() && time.Since(publicIP.at) < ttl {
		return pyjson.NewObject("ip", publicIP.ip, "source", publicIP.source, "error", publicIP.error, "checked", true, "enabled", true)
	}
	ip, source, lastErr := "", "", ""
	client := &http.Client{Timeout: 1500 * time.Millisecond, Transport: &http.Transport{Proxy: nil}}
	for _, u := range []string{"https://api.ipify.org", "https://ifconfig.me/ip"} {
		req, _ := http.NewRequest("GET", u, nil)
		req.Header.Set("User-Agent", "ARK-Studio/2.0 public-ip opt-in")
		resp, err := client.Do(req)
		if err != nil {
			lastErr = pytext.Prefix(err.Error(), 200)
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 128))
		resp.Body.Close()
		text := pytext.Strip(string(body))
		parsed := net.ParseIP(text)
		if parsed == nil {
			lastErr = pytext.Prefix("'"+text+"' does not appear to be an IPv4 or IPv6 address", 200)
			continue
		}
		if parsed.IsGlobalUnicast() && !parsed.IsPrivate() {
			ip, source, lastErr = parsed.String(), u, ""
			break
		}
		lastErr = "provider returned a non-public address"
	}
	if ip == "" && lastErr == "" {
		lastErr = "public IP lookup failed"
	}
	publicIP.at, publicIP.ip, publicIP.source, publicIP.error = time.Now(), ip, source, lastErr
	return pyjson.NewObject("ip", ip, "source", source, "error", lastErr, "checked", true, "enabled", true)
}

func isUnspecified(host string) bool {
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsUnspecified()
}

// baseURL is mobile._base_url.
func baseURL(host, scheme string, port any) (string, error) {
	clean, err := mobile.ValidateTunnelHost(host)
	if err != nil {
		return "", err
	}
	s := "http"
	if strings.ToLower(scheme) == "https" {
		s = "https"
	}
	def := 80
	if s == "https" {
		def = 443
	}
	p := def
	switch x := port.(type) {
	case int:
		p = x
	case nil:
	}
	if p == def {
		return s + "://" + clean + "/", nil
	}
	return s + "://" + clean + ":" + strconv.Itoa(p) + "/", nil
}

type candidate struct{ url, source string }

func (a *App) explicitPublicIP() string {
	text := strings.Trim(pytext.Strip(a.Cfg.PublicIP), "[]")
	if net.ParseIP(text) == nil {
		return ""
	}
	return text
}

func (a *App) publicIPURL(ip string) string {
	port := a.Port
	if port == 0 {
		port = 80
	}
	u, err := baseURL(ip, "http", port)
	if err != nil {
		return ""
	}
	return u
}

func portOrNil(port int) any {
	if port == 0 {
		return nil
	}
	return port
}

// pairingCandidates is mobile._pairing_candidates.
func (a *App) pairingCandidates(requestHost, requestScheme string, detection *pyjson.Object) []candidate {
	if public := pytext.Strip(a.mobilePublicURL()); public != "" {
		if u, err := mobile.NormalizePublicURL(public); err == nil {
			return []candidate{{u, a.mobilePublicSource()}}
		}
	}
	var out []candidate
	explicit := strings.Trim(pytext.Strip(a.Cfg.PublicIP), "[]")
	if explicit != "" && net.ParseIP(explicit) != nil {
		if u := a.publicIPURL(explicit); u != "" {
			out = append(out, candidate{u, "public_ip"})
		}
	}
	host := pytext.Strip(requestHost)
	if host != "" && !mobile.IsLoopbackHost(host) && !isUnspecified(host) {
		scheme := requestScheme
		if scheme == "" {
			scheme = "http"
		}
		if u, err := baseURL(host, scheme, portOrNil(a.Port)); err == nil {
			out = append(out, candidate{u, "request_host"})
		}
	}
	for _, ip := range privateIPv4() {
		if u, err := baseURL(ip, "http", portOrNil(a.Port)); err == nil {
			out = append(out, candidate{u, "lan"})
		}
	}
	if detection == nil && explicit == "" {
		detection = detectPublicIP(a.Cfg.DetectPublicIP)
	}
	if detection != nil && pyjson.Truthy(detection.Value("ip")) && explicit == "" {
		if u := a.publicIPURL(pyjson.Str(detection.Value("ip"))); u != "" {
			out = append(out, candidate{u, "detected_public_ip"})
		}
	}
	seen := map[string]bool{}
	var unique []candidate
	for _, c := range out {
		if !seen[c.url] {
			seen[c.url] = true
			unique = append(unique, c)
		}
	}
	return unique
}

// hostHeaderPort is mobile._host_header_port.
func hostHeaderPort(header string, fallback int) (string, int) {
	text := pytext.Strip(header)
	if text == "" {
		return "", fallback
	}
	host := urlHostname(text)
	port, ok, valid := urlPort(text)
	if !valid || !ok || port == 0 {
		return host, fallback
	}
	return host, port
}

var shlexSafe = regexp.MustCompile(`^[\w@%+=:,./-]+$`)

// shlexQuote is shlex.quote (ASCII \w).
func shlexQuote(s string) string {
	if s == "" {
		return "''"
	}
	if shlexSafe.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

func stringsToAny(xs []string) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

// connectionInfo is mobile.connection_info.
func (a *App) connectionInfo(hostHeader, requestScheme string) (*pyjson.Object, []candidate, error) {
	bind := a.BindHost
	if bind == "" {
		bind = "127.0.0.1"
	}
	port := a.Port
	public := pytext.Strip(a.mobilePublicURL()) // or the Cloudflare Tunnel's (mobile_tunnel.go)
	expose := a.Cfg.Expose
	loopback := mobile.IsLoopbackHost(bind)
	var lan []string
	if !loopback {
		lan = privateIPv4()
	}
	lanURLs := []string{}
	if port != 0 {
		for _, ip := range lan {
			lanURLs = append(lanURLs, "http://"+ip+":"+strconv.Itoa(port)+"/")
		}
	}
	reqHost, reqPort := hostHeaderPort(hostHeader, port)
	requestURL := ""
	if hostHeader != "" && !mobile.IsLoopbackHost(reqHost) && !isUnspecified(reqHost) {
		scheme := requestScheme
		if scheme == "" {
			scheme = "http"
		}
		if u, err := baseURL(reqHost, scheme, reqPort); err == nil {
			requestURL = u
		}
	}
	explicit := a.explicitPublicIP()
	detection := detectPublicIP(a.Cfg.DetectPublicIP && !loopback && public == "" && explicit == "")
	var candidates []candidate
	if !loopback || public != "" {
		rh := ""
		if requestURL != "" {
			rh = reqHost
		}
		candidates = a.pairingCandidates(rh, requestScheme, detection)
	}
	candidateURLs := []string{}
	for _, c := range candidates {
		candidateURLs = append(candidateURLs, c.url)
	}
	mode := "loopback"
	advertised := []string{}
	switch {
	case public != "":
		mode, advertised = "public", []string{public}
	case expose && !loopback:
		mode, advertised = "public", candidateURLs
	case !loopback:
		mode, advertised = "lan", lanURLs
	}
	tunnelPort := 8891
	if port != 0 {
		tunnelPort = port + 1
	}
	if raw := os.Getenv("ARK_TUNNEL_PORT"); raw != "" {
		n, err := pytext.Int(raw)
		if err != nil {
			return nil, nil, &pyerr.ValueError{Message: err.Error()}
		}
		tunnelPort = int(n)
	}
	sshTarget := pytext.Strip(os.Getenv("ARK_SSH_TARGET"))
	if sshTarget == "" {
		sshTarget = "user@server"
	}
	arkPort := port
	if arkPort == 0 {
		arkPort = 8890
	}
	if _, err := mobile.ValidatePort(int64(tunnelPort), "local port", 0, false); err != nil {
		return nil, nil, err
	}
	if _, err := mobile.ValidatePort(int64(arkPort), "ARK port", 0, false); err != nil {
		return nil, nil, err
	}
	if strings.ContainsAny(sshTarget, "\r\n\t ") {
		return nil, nil, &mobile.Error{Status: 400, Message: "SSH target must not contain whitespace", Code: "INVALID_SSH_TARGET"}
	}
	command := []string{"ssh", "-N", "-L", "0.0.0.0:" + strconv.Itoa(tunnelPort) + ":127.0.0.1:" + strconv.Itoa(arkPort), sshTarget}
	quoted := make([]string, len(command))
	for i, c := range command {
		quoted[i] = shlexQuote(c)
	}
	autoBase, autoSource := "", ""
	if len(candidates) > 0 {
		autoBase, autoSource = candidates[0].url, candidates[0].source
	}
	if mode == "loopback" {
		autoBase, autoSource = "", "loopback"
	}
	authRequired := a.Auth() != nil
	authUser, authNote := "", "No account is configured. ARK is loopback-only by default; it "+
		"refuses a public bind without authentication."
	if authRequired {
		authUser = a.Auth().Username
		authNote = "Sign in with the ARK account before the app or API responds. " +
			"The phone opens the login page first, then claims the pairing code."
	}
	detected := ""
	if len(lan) > 0 {
		detected = lan[0]
	}
	var publicOut any
	if public != "" {
		publicOut = public
	}
	var pairingBase any
	if autoBase != "" {
		pairingBase = autoBase
	}
	publicIPOut := explicit
	if publicIPOut == "" {
		publicIPOut = pyjson.Str(detection.Value("ip"))
	}
	ipSource := ""
	if explicit != "" {
		ipSource = "configured"
	} else if pyjson.Truthy(detection.Value("ip")) {
		ipSource = pyjson.Str(detection.Value("source"))
	}
	secure := mode == "loopback"
	https := false
	if public != "" {
		https = strings.HasPrefix(public, "https://")
		secure = https
	}
	info := pyjson.NewObject("mode", mode, "expose", expose, "loopback_only", mode == "loopback", "bind_host", bind,
		"port", int64(port), "public_url", publicOut, "advertised_urls", stringsToAny(advertised),
		"candidate_urls", stringsToAny(candidateURLs), "lan_urls", stringsToAny(lanURLs), "request_url", requestURL,
		"detected_ip", detected, "detected_port", int64(port), "detected_public_ip", detection.Value("ip"),
		"detected_public_ip_source", detection.Value("source"), "detected_public_ip_error", detection.Value("error"),
		"public_ip", publicIPOut, "public_ip_source", ipSource, "detect_public_ip_enabled", a.Cfg.DetectPublicIP,
		"pairing_auto", mode != "loopback" && autoBase != "", "pairing_base", pairingBase, "pairing_source", autoSource,
		"auth_required", authRequired, "auth_user", authUser, "auth_note", authNote,
		"tunnel", pyjson.NewObject("required", mode == "loopback", "command", strings.Join(quoted, " "),
			"argv", stringsToAny(command), "ssh_target", sshTarget, "local_port", int64(tunnelPort), "ark_port", int64(arkPort),
			"bind", "0.0.0.0", "helper", "python -m arkstudio mobile-tunnel --ssh "+sshTarget+" --local-port "+
				strconv.Itoa(tunnelPort)+" --ark-port "+strconv.Itoa(arkPort),
			"warning", "Run this on a phone-reachable computer, not on the phone. "+
				"It listens on every interface; use a trusted LAN, keep the "+
				"pairing read-only unless you need writes, and stop it afterwards."),
		"https", https, "secure_context", secure,
		"secure_context_note", "The desktop loopback URL is a secure context; a phone-facing LAN "+
			"HTTP URL is not, so install/offline caching may be unavailable.",
		"pwa_note", "Install and offline caching require a secure context (HTTPS or "+
			"localhost). Plain HTTP on a LAN may load the app but the service "+
			"worker and install prompt can be unavailable.",
		"reachability_note", "Addresses are detected from configuration, the request or this "+
			"machine's interfaces. NAT, port forwarding and firewall rules are "+
			"unknown to ARK; test the URL from the phone before relying on it.")
	return info, candidates, nil
}

func mobileErr(err error) error {
	if me, ok := err.(*mobile.Error); ok {
		return apiErr(me.Status, me.Message, me.Code)
	}
	return err
}

// hostHeaderFor is mobile._host_header.
func hostHeaderFor(host string, port int) string {
	text := pytext.Strip(host)
	if text == "" {
		return ""
	}
	if strings.HasPrefix(text, "[") && strings.HasSuffix(text, "]") {
		if port != 0 {
			return text + ":" + strconv.Itoa(port)
		}
		return text
	}
	if strings.Contains(text, ":") {
		if port != 0 {
			return "[" + text + "]:" + strconv.Itoa(port)
		}
		return "[" + text + "]"
	}
	if port != 0 {
		return text + ":" + strconv.Itoa(port)
	}
	return text
}

// resolvePairingBase is mobile.resolve_pairing_base.
func (a *App) resolvePairingBase(overrideHost string, overridePort any, overrideBase, requestHost string, requestPort int,
	requestScheme string) (string, string, error) {
	if public := pytext.Strip(a.mobilePublicURL()); public != "" {
		u, err := mobile.NormalizePublicURL(public)
		return u, a.mobilePublicSource(), err
	}
	if pytext.Strip(overrideBase) != "" {
		u, err := mobile.NormalizePublicURL(overrideBase)
		return u, "override_base", err
	}
	if host := pytext.Strip(overrideHost); host != "" {
		clean, err := mobile.ValidateTunnelHost(host)
		if err != nil {
			return "", "", err
		}
		info, _, err := a.connectionInfo("", "")
		if err != nil {
			return "", "", err
		}
		def := int(info.Value("tunnel").(*pyjson.Object).Value("local_port").(int64))
		if def == 0 {
			def = a.Port
		}
		port, err := mobile.ValidatePort(overridePort, "tunnel port", def, true)
		if err != nil {
			return "", "", err
		}
		u, err := baseURL(clean, "http", port)
		return u, "tunnel_target", err
	}
	info, _, err := a.connectionInfo(hostHeaderFor(requestHost, requestPort), requestScheme)
	if err != nil {
		return "", "", err
	}
	if b := info.Value("pairing_base"); pyjson.Truthy(b) {
		return pyjson.Str(b), pyjson.Str(info.Value("pairing_source")), nil
	}
	if m := info.Value("mode"); m == "public" || m == "lan" {
		return "", "lan_unresolved", nil
	}
	return "", "loopback", nil
}

// requestHostPort is Handler._request_host_port.
func (c *reqCtx) requestHostPort() (string, int) {
	header := c.header("Host")
	host := urlHostname(header)
	port, ok, valid := urlPort(header)
	if !valid || !ok || port == 0 {
		return host, c.app.Port
	}
	return host, port
}
