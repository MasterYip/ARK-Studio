// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

// Tiered Assistant API discovery, generic in-process API dispatch, and
// high-frequency shortcut tools (T-0582 / F-0138 / D-0384, Option C-1).
//
// Tools exposed when Env.API != nil (interactive Assistant only; NEVER exposed
// in read-only AI Search, Plugin Chat, or unattended Scheduled Runs):
//   - ark_api_list          (discovery filtered by caller's live T-0571 capabilities)
//   - ark_api_call          (tiered in-process HTTP bridge: Tier 0/1 exec, Tier 2 propose, Tier 3 deny)
//   - get_unit_comments     (Tier 0 shortcut)
//   - reply_comment         (Tier 1 shortcut)
//   - list_reviews          (Tier 0 shortcut)
//   - get_review            (Tier 0 shortcut)
//   - get_claim_checks      (Tier 0 shortcut)
//   - get_gpu_status        (Tier 0 shortcut)
//   - read_workspace_file   (Tier 0 shortcut)
//   - search_workspace      (Tier 0 shortcut)
//   - get_my_board          (Tier 0 shortcut)

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// APICallReq describes one ark_api_call invocation from the Assistant.
type APICallReq struct {
	Method  string
	Path    string
	Project string
	Query   map[string]string
	Body    *pyjson.Object
	Summary string
}

// APIBridge connects the Assistant to ARK's tiered in-process HTTP API.
// Implemented by internal/server so every call runs through real route guards,
// live T-0571 capabilities, secret redaction, response caps, and Tier 2
// confirmation staging.
type APIBridge interface {
	ListEndpoints(ctx context.Context, project, domain, query string, includeWrite bool) (*pyjson.Object, error)
	CallAPI(ctx context.Context, req APICallReq) (*pyjson.Object, bool, error)
	RunShell(ctx context.Context, req ShellReq) (*pyjson.Object, bool, error)
}

func freeObject() *pyjson.Object {
	return pyjson.NewObject("type", "object", "additionalProperties", true)
}

// APIToolSpecs returns the OpenAI-style tool schemas for ark_api_list,
// ark_api_call, and the high-frequency shortcut tools.
func APIToolSpecs(scoped bool) []any {
	props := func(kv ...any) *pyjson.Object {
		o := pyjson.NewObject(kv...)
		if scoped {
			o.Set("project", projectParam())
		}
		return o
	}
	read, write := "", ""
	if scoped {
		read = " Reads the current project unless project names another accessible one."
		write = " Targets the current project unless project names another accessible one."
	}

	return []any{
		fnSpec("ark_api_list",
			"Discover ARK Studio HTTP API endpoints permitted for the current user's live capabilities (Tier 0 read, Tier 1 scoped write, Tier 2 confirmation-gated; Tier 3 restricted endpoints are never listed). Use before calling unfamiliar endpoints with ark_api_call.",
			params(props(
				"domain", str(),
				"query", str(),
				"include_write", boolean(),
			))),
		fnSpec("ark_api_call",
			"Call an ARK Studio HTTP API endpoint in-process under the current user's live permissions. Tier 0 (reads) and Tier 1 (normal scoped writes) execute directly with secret redaction and response caps. Tier 2 (destructive/compute/governance) NEVER executes silently — it stages a confirmation proposal card (requires_confirmation=true) for the user to approve or cancel. Tier 3 dangerous/admin endpoints are blocked.",
			params(props(
				"method", enum([]any{"GET", "POST", "PATCH", "PUT", "DELETE"}),
				"path", str(),
				"query", freeObject(),
				"body", freeObject(),
				"summary", str(),
			), "method", "path")),
		fnSpec("get_unit_comments",
			"Read all comments and replies on an ARK unit by UID or numeric id."+read,
			params(props("ref", str()), "ref")),
		fnSpec("reply_comment",
			"Post a comment or reply on an ARK unit (Tier 1 scoped write, requires edit_graph)."+write,
			params(props(
				"ref", str(),
				"body", str(),
				"reply_to", integer(1, 0),
				"kind", enum([]any{"comment", "note", "decision", "question"}),
			), "ref", "body")),
		fnSpec("list_reviews",
			"List review groups in the project, optionally filtered by status (review or sent-back)."+read,
			params(props("status", str()))),
		fnSpec("get_review",
			"Read one review group by id (e.g. RG-001) including members, rounds, comments, and claim checks."+read,
			params(props("id", str()), "id")),
		fnSpec("get_claim_checks",
			"Run or read the claim-check verification report for an ARK unit."+read,
			params(props("ref", str(), "review_note", str()), "ref")),
		fnSpec("get_gpu_status",
			"Inspect GPU cluster status, servers, queue, and recent jobs (default view: dashboard)."+read,
			params(props("view", enum([]any{"dashboard", "status", "servers", "queue", "jobs"})))),
		fnSpec("read_workspace_file",
			"Read a text file from the project's workspace folder (returns content and base_hash; secrets redacted)."+read,
			params(props("path", str()), "path")),
		fnSpec("search_workspace",
			"Search the project's workspace files by content (mode=grep, default) or filename (mode=files)."+read,
			params(props(
				"query", str(),
				"mode", enum([]any{"grep", "files"}),
				"glob", str(),
				"limit", integer(1, 200),
			), "query")),
		fnSpec("get_my_board",
			"Read the caller's cross-project My Board (pending decisions, reviews, comment replies, waiting agent sessions, and assigned units). Pass project to filter to one project, or omit for all accessible projects.",
			params(props("fresh", boolean()))),
		ShellToolSpec(scoped),
	}
}

func stringMapArg(v any) map[string]string {
	o, ok := v.(*pyjson.Object)
	if !ok || o == nil || o.Len() == 0 {
		return nil
	}
	out := make(map[string]string, o.Len())
	for _, k := range o.Keys() {
		val := o.Value(k)
		if val == nil {
			continue
		}
		out[k] = pyjson.Str(val)
	}
	return out
}

func (e *Env) executeAPITool(name string, args *pyjson.Object) (*pyjson.Object, bool, error, bool) {
	switch name {
	case "ark_api_list", "ark_api_call", "run_shell_command",
		"get_unit_comments", "reply_comment",
		"list_reviews", "get_review", "get_claim_checks",
		"get_gpu_status", "read_workspace_file", "search_workspace",
		"get_my_board":
	default:
		return nil, false, nil, false
	}
	if e.API == nil {
		return nil, false, valueErr("ARK API tools are not available in this Assistant context."), true
	}
	proj := projectArg(args)
	switch name {
	case "ark_api_list":
		includeWrite := true
		if v, ok := args.Get("include_write"); ok {
			includeWrite = pyjson.Truthy(v)
		}
		res, err := e.API.ListEndpoints(e.Ctx, proj, pytext.Strip(orEmpty(args.Value("domain"))), pytext.Strip(orEmpty(args.Value("query"))), includeWrite)
		return res, false, err, true

	case "ark_api_call":
		method := strings.ToUpper(pytext.Strip(orEmpty(args.Value("method"))))
		path := pytext.Strip(orEmpty(args.Value("path")))
		if method == "" || path == "" {
			return nil, false, valueErr("method and path are required"), true
		}
		var body *pyjson.Object
		if b, ok := args.Value("body").(*pyjson.Object); ok {
			body = b
		}
		res, didWrite, err := e.API.CallAPI(e.Ctx, APICallReq{
			Method:  method,
			Path:    path,
			Project: proj,
			Query:   stringMapArg(args.Value("query")),
			Body:    body,
			Summary: pytext.Strip(orEmpty(args.Value("summary"))),
		})
		return res, didWrite, err, true

	case "run_shell_command":
		res, didWrite, err := e.executeShellTool(args)
		return res, didWrite, err, true

	case "get_unit_comments":
		ref := pytext.Strip(orEmpty(args.Value("ref")))
		if ref == "" {
			return nil, false, valueErr("ref is required"), true
		}
		res, didWrite, err := e.API.CallAPI(e.Ctx, APICallReq{
			Method:  "GET",
			Path:    "/api/units/" + url.PathEscape(ref) + "/comments",
			Project: proj,
		})
		return res, didWrite, err, true

	case "reply_comment":
		if e.PermissionMode() == "read_only" {
			return permissionModeDeniedResult("read_only", "reply_comment"), false, nil, true
		}
		ref := pytext.Strip(orEmpty(args.Value("ref")))
		bodyText := pytext.Strip(orEmpty(args.Value("body")))
		if ref == "" || bodyText == "" {
			return nil, false, valueErr("ref and body are required"), true
		}
		payload := pyjson.NewObject("body", bodyText)
		if k := pytext.Strip(orEmpty(args.Value("kind"))); k != "" {
			payload.Set("kind", k)
		}
		if rt, ok := args.Get("reply_to"); ok && pyjson.Truthy(rt) {
			payload.Set("reply_to", rt)
		}
		res, didWrite, err := e.API.CallAPI(e.Ctx, APICallReq{
			Method:  "POST",
			Path:    "/api/units/" + url.PathEscape(ref) + "/comments",
			Project: proj,
			Body:    payload,
		})
		return res, didWrite, err, true

	case "list_reviews":
		q := map[string]string{}
		if st := pytext.Strip(orEmpty(args.Value("status"))); st != "" {
			q["status"] = st
		}
		res, didWrite, err := e.API.CallAPI(e.Ctx, APICallReq{
			Method:  "GET",
			Path:    "/api/reviews",
			Project: proj,
			Query:   q,
		})
		return res, didWrite, err, true

	case "get_review":
		id := pytext.Strip(orEmpty(args.Value("id")))
		if id == "" {
			return nil, false, valueErr("id is required"), true
		}
		res, didWrite, err := e.API.CallAPI(e.Ctx, APICallReq{
			Method:  "GET",
			Path:    "/api/reviews/" + url.PathEscape(id),
			Project: proj,
		})
		return res, didWrite, err, true

	case "get_claim_checks":
		ref := pytext.Strip(orEmpty(args.Value("ref")))
		if ref == "" {
			return nil, false, valueErr("ref is required"), true
		}
		q := map[string]string{}
		if rn := pytext.Strip(orEmpty(args.Value("review_note"))); rn != "" {
			q["review_note"] = rn
		}
		res, didWrite, err := e.API.CallAPI(e.Ctx, APICallReq{
			Method:  "GET",
			Path:    "/api/units/" + url.PathEscape(ref) + "/claim-checks",
			Project: proj,
			Query:   q,
		})
		return res, didWrite, err, true

	case "get_gpu_status":
		view := strings.ToLower(pytext.Strip(orEmpty(args.Value("view"))))
		path := "/api/gpu/dashboard"
		switch view {
		case "", "dashboard":
			path = "/api/gpu/dashboard"
		case "status":
			path = "/api/gpu/status"
		case "servers":
			path = "/api/gpu/servers"
		case "queue":
			path = "/api/gpu/queue"
		case "jobs":
			path = "/api/gpu/jobs"
		default:
			return nil, false, valueErr("view must be dashboard, status, servers, queue, or jobs"), true
		}
		res, didWrite, err := e.API.CallAPI(e.Ctx, APICallReq{
			Method:  "GET",
			Path:    path,
			Project: proj,
		})
		return res, didWrite, err, true

	case "read_workspace_file":
		p := pytext.Strip(orEmpty(args.Value("path")))
		if p == "" {
			return nil, false, valueErr("path is required"), true
		}
		res, didWrite, err := e.API.CallAPI(e.Ctx, APICallReq{
			Method:  "GET",
			Path:    "/api/workspace/file",
			Project: proj,
			Query:   map[string]string{"path": p},
		})
		return res, didWrite, err, true

	case "search_workspace":
		qText := pytext.Strip(orEmpty(args.Value("query")))
		if qText == "" {
			return nil, false, valueErr("query is required"), true
		}
		mode := strings.ToLower(pytext.Strip(orEmpty(args.Value("mode"))))
		path := "/api/workspace/grep"
		if mode == "files" {
			path = "/api/workspace/search"
		} else if mode != "" && mode != "grep" {
			return nil, false, valueErr("mode must be grep or files"), true
		}
		q := map[string]string{"q": qText}
		if g := pytext.Strip(orEmpty(args.Value("glob"))); g != "" {
			q["glob"] = g
		}
		if lim, err := intArg(args.Value("limit"), 0); err != nil {
			return nil, false, err, true
		} else if lim > 0 {
			q["limit"] = strconv.FormatInt(clampInt(lim, 1, 200), 10)
		}
		res, didWrite, err := e.API.CallAPI(e.Ctx, APICallReq{
			Method:  "GET",
			Path:    path,
			Project: proj,
			Query:   q,
		})
		return res, didWrite, err, true

	case "get_my_board":
		q := map[string]string{}
		if proj != "" {
			q["project"] = proj
		}
		if pyjson.Truthy(args.Value("fresh")) {
			q["fresh"] = "1"
		}
		res, didWrite, err := e.API.CallAPI(e.Ctx, APICallReq{
			Method:  "GET",
			Path:    "/api/me/board",
			Project: proj,
			Query:   q,
		})
		return res, didWrite, err, true
	}
	return nil, false, nil, false
}
