// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package main

// SSH-equivalent CLI helper for external tunneled devices (T-0929):
//   ark-server device list
//   ark-server device exec <id> [--cwd PATH] [--timeout SEC] -- <cmd...>
//   ark-server device ls   <id> [path]
//   ark-server device cat  <id> <remote_path>
//   ark-server device cp   <local> <id>:<remote> | <id>:<remote> <local>
//   ark-server device job  launch|poll|logs|cancel <id> ...

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

func deviceCommand(argv []string, out, errOut io.Writer) int {
	if len(argv) == 0 || argv[0] == "-h" || argv[0] == "--help" {
		fmt.Fprintln(out, "Usage: ark-server device <list|exec|ls|cat|cp|job> [args...]")
		return 0
	}
	sub := argv[0]
	rest := argv[1:]
	switch sub {
	case "list", "ls-devices":
		return deviceListCmd(rest, out, errOut)
	case "exec", "run":
		return deviceExecCmd(rest, out, errOut)
	case "ls":
		return deviceFSLsCmd(rest, out, errOut)
	case "cat":
		return deviceFSCatCmd(rest, out, errOut)
	case "cp":
		return deviceFSCpCmd(rest, out, errOut)
	case "job":
		return deviceJobCmd(rest, out, errOut)
	default:
		fmt.Fprintf(errOut, "ark-server device: unknown subcommand %q (want list, exec, ls, cat, cp, job)\n", sub)
		return 2
	}
}

func deviceAPICall(method, path string, body any, timeout time.Duration) (map[string]any, int, error) {
	base := strings.TrimRight(strings.TrimSpace(firstEnv("ARK_URL")), "/")
	if base == "" {
		base = "http://127.0.0.1:8890"
	}
	tok := firstEnv("ARKT", "ARK_AGENT_TOKEN", "ARK_TOKEN")
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, base+path, reader)
	if err != nil {
		return nil, 0, err
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if proj := strings.TrimSpace(os.Getenv("ARK_PROJECT")); proj != "" {
		req.Header.Set("X-ARK-Project", proj)
	}
	if sess := strings.TrimSpace(os.Getenv("ARK_SESSION_ID")); sess != "" {
		req.Header.Set("X-ARK-Session", sess)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode >= 400 {
		msg := string(bytes.TrimSpace(raw))
		if e, ok := out["error"].(string); ok && e != "" {
			msg = e
		}
		return out, resp.StatusCode, fmt.Errorf("HTTP %d: %s", resp.StatusCode, msg)
	}
	return out, resp.StatusCode, nil
}

func deviceListCmd(argv []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("device list", flag.ContinueOnError)
	fs.SetOutput(errOut)
	asJSON := fs.Bool("json", false, "Print raw JSON")
	if err := fs.Parse(argv); err != nil {
		return 2
	}
	res, _, err := deviceAPICall("GET", "/api/agent/v1/devices", nil, 20*time.Second)
	if err != nil {
		fmt.Fprintf(errOut, "ark-server device list: %v\n", err)
		return 1
	}
	if *asJSON {
		enc, _ := json.MarshalIndent(res, "", "  ")
		fmt.Fprintln(out, string(enc))
		return 0
	}
	devs, _ := res["devices"].([]any)
	if len(devs) == 0 {
		fmt.Fprintln(out, "No external devices connected.")
		return 0
	}
	for _, raw := range devs {
		d, _ := raw.(map[string]any)
		status := "offline"
		if b, _ := d["online"].(bool); b {
			status = "online"
		}
		pref := ""
		if b, _ := d["preferred"].(bool); b {
			pref = " [preferred]"
		}
		fmt.Fprintf(out, "%-24s %-8s %-12s %s/%s  scope=%s%s\n",
			d["id"], status, d["mode"], d["os"], d["arch"], d["scope"], pref)
	}
	return 0
}

func deviceExecCmd(argv []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("device exec", flag.ContinueOnError)
	fs.SetOutput(errOut)
	cwd := fs.String("cwd", "", "Working directory on remote device")
	timeoutSec := fs.Int("timeout", 60, "Command timeout in seconds")
	if err := fs.Parse(argv); err != nil {
		return 2
	}
	pos := fs.Args()
	if len(pos) < 2 {
		fmt.Fprintln(errOut, "Usage: ark-server device exec [--cwd PATH] [--timeout SEC] <device_id> -- <cmd...>")
		return 2
	}
	devID := pos[0]
	cmd := strings.Join(pos[1:], " ")
	res, _, err := deviceAPICall("POST", "/api/agent/v1/devices/"+url.PathEscape(devID)+"/exec", map[string]any{
		"cmd":         cmd,
		"cwd":         *cwd,
		"timeout_sec": *timeoutSec,
	}, time.Duration(max(15, *timeoutSec+15))*time.Second)
	if err != nil {
		fmt.Fprintf(errOut, "ark-server device exec: %v\n", err)
		return 1
	}
	if stdoutStr, _ := res["stdout"].(string); stdoutStr != "" {
		io.WriteString(out, stdoutStr) //nolint:errcheck
	}
	if stderrStr, _ := res["stderr"].(string); stderrStr != "" {
		io.WriteString(errOut, stderrStr) //nolint:errcheck
	}
	if code, ok := res["exit_code"].(float64); ok && int(code) != 0 {
		return int(code)
	}
	return 0
}

func deviceFSLsCmd(argv []string, out, errOut io.Writer) int {
	if len(argv) < 1 {
		fmt.Fprintln(errOut, "Usage: ark-server device ls <device_id> [path]")
		return 2
	}
	devID := argv[0]
	remotePath := ""
	if len(argv) > 1 {
		remotePath = argv[1]
	}
	q := url.Values{"op": {"list"}, "path": {remotePath}}
	res, _, err := deviceAPICall("GET", "/api/agent/v1/devices/"+url.PathEscape(devID)+"/fs?"+q.Encode(), nil, 30*time.Second)
	if err != nil {
		fmt.Fprintf(errOut, "ark-server device ls: %v\n", err)
		return 1
	}
	entries, _ := res["entries"].([]any)
	for _, raw := range entries {
		e, _ := raw.(map[string]any)
		kind := "-"
		if d, _ := e["is_dir"].(bool); d {
			kind = "d"
		}
		size, _ := e["size"].(float64)
		fmt.Fprintf(out, "%s %10.0f  %s\n", kind, size, e["name"])
	}
	return 0
}

func deviceFSCatCmd(argv []string, out, errOut io.Writer) int {
	if len(argv) < 2 {
		fmt.Fprintln(errOut, "Usage: ark-server device cat <device_id> <remote_path>")
		return 2
	}
	q := url.Values{"op": {"read"}, "path": {argv[1]}}
	res, _, err := deviceAPICall("GET", "/api/agent/v1/devices/"+url.PathEscape(argv[0])+"/fs?"+q.Encode(), nil, 30*time.Second)
	if err != nil {
		fmt.Fprintf(errOut, "ark-server device cat: %v\n", err)
		return 1
	}
	content, _ := res["content"].(string)
	io.WriteString(out, content) //nolint:errcheck
	return 0
}

func deviceFSCpCmd(argv []string, out, errOut io.Writer) int {
	if len(argv) < 2 {
		fmt.Fprintln(errOut, "Usage: ark-server device cp <local> <device_id>:<remote>  OR  <device_id>:<remote> <local>")
		return 2
	}
	src, dst := argv[0], argv[1]
	srcDev, srcPath, srcRemote := strings.Cut(src, ":")
	dstDev, dstPath, dstRemote := strings.Cut(dst, ":")
	if srcRemote == dstRemote {
		fmt.Fprintln(errOut, "ark-server device cp: specify exactly one remote <device_id>:<path> operand")
		return 2
	}
	if dstRemote {
		data, err := os.ReadFile(src)
		if err != nil {
			fmt.Fprintf(errOut, "ark-server device cp: %v\n", err)
			return 1
		}
		_, _, err = deviceAPICall("POST", "/api/agent/v1/devices/"+url.PathEscape(dstDev)+"/fs", map[string]any{
			"op":          "write",
			"path":        dstPath,
			"content_b64": base64.StdEncoding.EncodeToString(data),
			"mkdir_all":   true,
		}, 60*time.Second)
		if err != nil {
			fmt.Fprintf(errOut, "ark-server device cp: %v\n", err)
			return 1
		}
		fmt.Fprintf(out, "copied %d bytes -> %s:%s\n", len(data), dstDev, dstPath)
		return 0
	}
	q := url.Values{"op": {"read"}, "path": {srcPath}, "encoding": {"base64"}}
	res, _, err := deviceAPICall("GET", "/api/agent/v1/devices/"+url.PathEscape(srcDev)+"/fs?"+q.Encode(), nil, 60*time.Second)
	if err != nil {
		fmt.Fprintf(errOut, "ark-server device cp: %v\n", err)
		return 1
	}
	b64, _ := res["content_b64"].(string)
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		fmt.Fprintf(errOut, "ark-server device cp: decode: %v\n", err)
		return 1
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		fmt.Fprintf(errOut, "ark-server device cp: %v\n", err)
		return 1
	}
	fmt.Fprintf(out, "copied %d bytes <- %s:%s\n", len(data), srcDev, srcPath)
	return 0
}

func deviceJobCmd(argv []string, out, errOut io.Writer) int {
	if len(argv) < 2 {
		fmt.Fprintln(errOut, "Usage: ark-server device job <launch|poll|logs|cancel> <device_id> [args...]")
		return 2
	}
	action, devID, rest := argv[0], argv[1], argv[2:]
	var (
		res map[string]any
		err error
	)
	switch action {
	case "launch":
		fs := flag.NewFlagSet("device job launch", flag.ContinueOnError)
		fs.SetOutput(errOut)
		cwd := fs.String("cwd", "", "Working directory")
		if perr := fs.Parse(rest); perr != nil {
			return 2
		}
		cmd := strings.Join(fs.Args(), " ")
		res, _, err = deviceAPICall("POST", "/api/agent/v1/devices/"+url.PathEscape(devID)+"/jobs", map[string]any{
			"command":  cmd,
			"work_dir": *cwd,
		}, 30*time.Second)
	case "poll":
		if len(rest) < 1 {
			fmt.Fprintln(errOut, "Usage: ark-server device job poll <device_id> <job_id>")
			return 2
		}
		res, _, err = deviceAPICall("GET", "/api/agent/v1/devices/"+url.PathEscape(devID)+"/jobs/"+url.PathEscape(rest[0]), nil, 20*time.Second)
	case "logs":
		if len(rest) < 1 {
			fmt.Fprintln(errOut, "Usage: ark-server device job logs <device_id> <job_id>")
			return 2
		}
		res, _, err = deviceAPICall("GET", "/api/agent/v1/devices/"+url.PathEscape(devID)+"/jobs/"+url.PathEscape(rest[0])+"/logs", nil, 20*time.Second)
	case "cancel":
		if len(rest) < 1 {
			fmt.Fprintln(errOut, "Usage: ark-server device job cancel <device_id> <job_id>")
			return 2
		}
		res, _, err = deviceAPICall("POST", "/api/agent/v1/devices/"+url.PathEscape(devID)+"/jobs/"+url.PathEscape(rest[0])+"/cancel", map[string]any{}, 20*time.Second)
	default:
		fmt.Fprintf(errOut, "ark-server device job: unknown action %q\n", action)
		return 2
	}
	if err != nil {
		fmt.Fprintf(errOut, "ark-server device job %s: %v\n", action, err)
		return 1
	}
	enc, _ := json.MarshalIndent(res, "", "  ")
	fmt.Fprintln(out, string(enc))
	return 0
}
