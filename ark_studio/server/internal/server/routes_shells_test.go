// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// wsClient is a minimal WebSocket client for the terminal tests.
type wsClient struct {
	nc net.Conn
	r  *bufio.Reader
}

func (w *wsClient) send(op byte, data []byte) {
	b := []byte{0x80 | op}
	switch n := len(data); {
	case n < 126:
		b = append(b, 0x80|byte(n))
	default:
		b = append(b, 0x80|126, byte(n>>8), byte(n))
	}
	mask := []byte{9, 8, 7, 6}
	b = append(b, mask...)
	for i, c := range data {
		b = append(b, c^mask[i&3])
	}
	w.nc.Write(b) //nolint:errcheck
}

func (w *wsClient) read() (byte, []byte, error) {
	var h [2]byte
	if _, err := io.ReadFull(w.r, h[:]); err != nil {
		return 0, nil, err
	}
	n := int(h[1] & 0x7F)
	if n == 126 {
		var b [2]byte
		io.ReadFull(w.r, b[:]) //nolint:errcheck
		n = int(binary.BigEndian.Uint16(b[:]))
	} else if n == 127 {
		var b [8]byte
		io.ReadFull(w.r, b[:]) //nolint:errcheck
		n = int(binary.BigEndian.Uint64(b[:]))
	}
	data := make([]byte, n)
	_, err := io.ReadFull(w.r, data)
	return h[0] & 0x0F, data, err
}

// shellDial opens the terminal's WebSocket; status is the HTTP status.
func shellDial(t *testing.T, srv *httptest.Server, path string, headers map[string]string) (*wsClient, int) {
	t.Helper()
	nc, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nc.Close() })
	nc.SetDeadline(time.Now().Add(60 * time.Second)) //nolint:errcheck
	req := "GET " + path + " HTTP/1.1\r\nHost: 127.0.0.1:8765\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n"
	for k, v := range headers {
		if v != "" {
			req += k + ": " + v + "\r\n"
		}
	}
	io.WriteString(nc, req+"\r\n") //nolint:errcheck
	r := bufio.NewReader(nc)
	resp, err := http.ReadResponse(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 101 {
		resp.Body.Close()
		return nil, resp.StatusCode
	}
	return &wsClient{nc: nc, r: r}, 101
}

type shellHello struct {
	Type   string `json:"type"`
	Offset int64  `json:"offset"`
	Reset  bool   `json:"reset"`
	Code   int    `json:"code"`
}

// collect reads until want shows up in the output (or the exit message).
func (w *wsClient) collect(t *testing.T, want string) ([]byte, []shellHello) {
	t.Helper()
	var out []byte
	var msgs []shellHello
	for {
		op, data, err := w.read()
		if err != nil {
			t.Fatalf("read: %v; no %q in %q", err, want, out)
		}
		switch op {
		case 2:
			out = append(out, data...)
		case 1:
			var m shellHello
			json.Unmarshal(data, &m) //nolint:errcheck
			msgs = append(msgs, m)
			if m.Type == "exit" && want == "" {
				return out, msgs
			}
		case 8:
			t.Fatalf("closed; no %q in %q", want, out)
		}
		if want != "" && bytes.Contains(out, []byte(want)) {
			return out, msgs
		}
	}
}

func shellCmd(unix, windows string) []byte {
	if runtime.GOOS == "windows" {
		return []byte(windows + "\r")
	}
	return []byte(unix + "\r")
}

// adminApp: owner (org owner), ana (project admin), vic (viewer).
func adminApp(t *testing.T) (*App, string) {
	app, team := permApp(t)
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	anaID, _ := app.Org.UserIDFor(ctx, "ana")
	if err := app.Org.SetProjectGrant(ctx, team, anaID, "admin", ownerID); err != nil {
		t.Fatal(err)
	}
	return app, team
}

func shellsSupported(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("no pseudo-terminal on", runtime.GOOS)
	}
}

func TestShellOverWebSocket(t *testing.T) {
	t.Parallel()
	shellsSupported(t)
	app, team := adminApp(t)
	setIsolation(t, app, map[string]any{"enforced": false})
	setTerminals(t, app, map[string]any{"enabled": true})
	srv := httptest.NewServer(app)
	defer srv.Close()
	owner := as(app, "owner", team)
	shell := ""
	if runtime.GOOS == "windows" {
		shell = "powershell"
	}
	r := gpuCall(t, app, "POST", shellsPath, map[string]any{"cols": 90, "rows": 25, "shell": shell, "title": "build"}, owner)
	if r.code != 200 {
		t.Fatalf("create: %d %s", r.code, r.raw)
	}
	term := r.body["terminal"].(map[string]any)
	id := term["id"].(string)
	if term["title"] != "build" || term["status"] != "running" {
		t.Fatalf("terminal %v", term)
	}
	t.Cleanup(func() { gpuCall(t, app, "POST", shellsPath+"/"+id+"/kill", map[string]any{}, owner) })
	ticket := func(user map[string]string) string {
		r := gpuCall(t, app, "POST", shellsPath+"/"+id+"/ticket", map[string]any{}, user)
		if r.code != 200 {
			t.Fatalf("ticket: %d %s", r.code, r.raw)
		}
		return r.body["ticket"].(string)
	}
	ws := func(tk string, offset int64, extra map[string]string) (*wsClient, int) {
		h := map[string]string{"Cookie": owner["Cookie"], "Origin": "http://127.0.0.1:8765"}
		for k, v := range extra {
			h[k] = v
		}
		return shellDial(t, srv, shellsPath+"/"+id+"/ws?ticket="+tk+"&offset="+itoa64(offset), h)
	}

	c, status := ws(ticket(owner), 0, nil)
	if status != 101 {
		t.Fatalf("upgrade: %d", status)
	}
	c.send(2, shellCmd(`echo ARK_$((40+2))`, `echo "ARK_$(40+2)"`))
	out, msgs := c.collect(t, "ARK_42")
	if len(msgs) == 0 || msgs[0].Type != "hello" || msgs[0].Offset != 0 {
		t.Fatalf("hello %+v", msgs)
	}
	c.send(1, []byte(`{"type":"resize","cols":111,"rows":33}`))
	c.send(2, shellCmd(`echo "W$(stty size | tr ' ' x)"`, `echo "W$($Host.UI.RawUI.WindowSize.Width)x$($Host.UI.RawUI.WindowSize.Height)"`))
	want := "W33x111"
	if runtime.GOOS == "windows" {
		want = "W111x33"
	}
	more, _ := c.collect(t, want)
	seen := int64(len(out) + len(more))
	c.nc.Close()

	// A used ticket, someone else's ticket, no Origin or another origin: refused.
	tk := ticket(owner)
	if _, status := ws(tk, 0, map[string]string{"Origin": "https://evil.example"}); status != 403 {
		t.Fatalf("cross-origin upgrade: %d", status)
	}
	if _, status := ws(tk, 0, nil); status != 403 {
		t.Fatalf("ticket used after a refusal: %d", status)
	}
	if _, status := ws(ticket(owner), 0, map[string]string{"Origin": ""}); status != 403 {
		t.Fatalf("upgrade without Origin: %d", status)
	}
	if _, status := ws("nope", 0, nil); status != 403 {
		t.Fatalf("bad ticket: %d", status)
	}
	if _, status := ws(ticket(owner), 0, map[string]string{"Cookie": as(app, "ana", team)["Cookie"]}); status != 403 {
		t.Fatalf("ana used the owner's ticket: %d", status)
	}
	// Other people neither list nor reach it.
	ana := as(app, "ana", team)
	if r := gpuCall(t, app, "GET", shellsPath, nil, ana); r.code != 200 || len(r.body["terminals"].([]any)) != 0 {
		t.Fatalf("ana lists: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", shellsPath+"/"+id+"/ticket", map[string]any{}, ana); r.code != 404 {
		t.Fatalf("ana tickets the owner's terminal: %d %s", r.code, r.raw)
	}

	// Reattach from the last offset: no replayed bytes, the session lives on.
	c, status = ws(ticket(owner), seen, nil)
	if status != 101 {
		t.Fatalf("reattach: %d", status)
	}
	c.send(2, shellCmd(`echo AGAIN_$((2+3))`, `echo "AGAIN_$(2+3)"`))
	out, msgs = c.collect(t, "AGAIN_5")
	if msgs[0].Reset || msgs[0].Offset != seen || bytes.Contains(out, []byte("ARK_42")) {
		t.Fatalf("reattach replayed old output: %+v %q", msgs[0], out)
	}
	c.nc.Close()
	// A reload (offset 0) replays the scrollback.
	c, _ = ws(ticket(owner), 0, nil)
	if out, _ := c.collect(t, "AGAIN_5"); !bytes.Contains(out, []byte("ARK_42")) {
		t.Fatalf("replay misses earlier output: %q", out)
	}
	// Ctrl+C interrupts; exit ends the socket with the code.
	c.send(2, shellCmd("sleep 60", "Start-Sleep -Seconds 60"))
	time.Sleep(700 * time.Millisecond)
	c.send(2, []byte{3})
	time.Sleep(300 * time.Millisecond)
	c.send(2, shellCmd(`echo INT_$((3+4))`, `echo "INT_$(3+4)"`))
	c.collect(t, "INT_7")
	c.send(2, shellCmd("exit 4", "exit 4"))
	_, msgs = c.collect(t, "")
	if last := msgs[len(msgs)-1]; last.Type != "exit" || last.Code != 4 {
		t.Fatalf("exit %+v", msgs)
	}
	// Audited: open and close, never the input.
	waitAudit(t, app, "terminal.close")
	rows := auditRows(t, app)
	joined := strings.Join(rows, "\n")
	if !strings.Contains(joined, "terminal.open") || !strings.Contains(joined, `"exit_code": 4`) || strings.Contains(joined, "ARK_") {
		t.Fatalf("audit %s", joined)
	}
}

func itoa64(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func auditRows(t *testing.T, app *App) []string {
	t.Helper()
	var rows []string
	for _, r := range orgRows(t, app, "SELECT action, detail_json FROM audit WHERE action LIKE 'terminal.%' ORDER BY rowid") {
		rows = append(rows, r.Str("action")+" "+r.Str("detail_json"))
	}
	return rows
}

func waitAudit(t *testing.T, app *App, action string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(strings.Join(auditRows(t, app), "\n"), action) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("no %s in the audit log", action)
}

func TestShellPermissions(t *testing.T) {
	t.Parallel()
	app, team := adminApp(t)
	setIsolation(t, app, map[string]any{"enforced": false})
	setTerminals(t, app, map[string]any{"enabled": true})
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	vicID, _ := app.Org.UserIDFor(ctx, "vic")
	if err := app.Org.SetProjectGrant(ctx, team, vicID, "write", ownerID); err != nil {
		t.Fatal(err)
	}
	// Write access is not enough: terminals need project admin.
	vic := as(app, "vic", team)
	for _, c := range []struct{ method, path string }{{"POST", shellsPath}, {"GET", shellsPath}} {
		if r := gpuCall(t, app, c.method, c.path, map[string]any{}, vic); r.code != 403 {
			t.Fatalf("writer %s %s: %d %s", c.method, c.path, r.code, r.raw)
		}
	}
	// Agent tokens cannot open terminals.
	tok := map[string]string{"X-ARK-Token": app.AgentToken(), "X-ARK-Project": team}
	if r := gpuCall(t, app, "POST", shellsPath, map[string]any{}, tok); r.code == 200 {
		t.Fatalf("agent token opened a terminal: %s", r.raw)
	}
	// Cross-origin POSTs are refused before anything starts.
	owner := as(app, "owner", team)
	owner["Origin"] = "https://evil.example"
	if r := gpuCall(t, app, "POST", shellsPath, map[string]any{}, owner); r.code != 403 {
		t.Fatalf("cross-origin create: %d %s", r.code, r.raw)
	}
	if n := len(app.Shells.List(team, "owner").Value("terminals").([]any)); n != 0 {
		t.Fatalf("%d terminals started", n)
	}
}

// Under session isolation a terminal runs as the person's Linux account,
// and is refused without one; it never falls back to the server account.
func TestShellLinuxIsolation(t *testing.T) {
	app, team := adminApp(t)
	setIsolation(t, app, map[string]any{"enforced": true})
	setTerminals(t, app, map[string]any{"enabled": true})
	ctx := context.Background()
	anaID, _ := app.Org.UserIDFor(ctx, "ana")
	ana := as(app, "ana", team)
	r := gpuCall(t, app, "POST", shellsPath, map[string]any{}, ana)
	if r.code != 403 || r.errCode() != codeLinuxRequired {
		t.Fatalf("no account: %d %s", r.code, r.raw)
	}
	// The one-command terminal is refused too (it runs as the server account).
	if err := app.Org.DB.Exec("INSERT INTO linux_accounts(user_id,account,assigned_by,created_at) VALUES('" + anaID +
		"','alice','','2026-11-30T00:00:00+00:00')"); err != nil {
		t.Fatal(err)
	}
	if r := gpuCall(t, app, "POST", "/api/workspace/terminals", map[string]any{"command": "echo hi"}, ana); r.code != 403 ||
		r.errCode() != "TERMINAL_LINUX_ACCOUNT" {
		t.Fatalf("one-command terminal under isolation: %d %s", r.code, r.raw)
	}
	// An assigned account that the host cannot switch to refuses the terminal.
	t.Setenv("ARK_SUDO_BINARY", filepath.Join(t.TempDir(), "no-sudo"))
	if r := gpuCall(t, app, "POST", shellsPath, map[string]any{}, ana); r.code == 200 {
		t.Fatalf("a failed account switch opened a server-account shell: %s", r.raw)
	}
	if n := len(app.Shells.List(team, "ana").Value("terminals").([]any)); n != 0 {
		t.Fatalf("ana has %d terminals", n)
	}
	// The organization owner is exempt (runs as the server account), as for agent sessions.
	if got, err := app.sessionLinuxFor(ctx, "owner"); err != nil || got.Account != "" || got.Reason != "owner" {
		t.Fatalf("owner: %+v %v", got, err)
	}
}
