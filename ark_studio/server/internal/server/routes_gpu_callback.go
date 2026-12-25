// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// routes_gpu_callback.go serves the single-job least-privilege external
// webhook callback endpoints:
//   POST /api/callbacks/queue/<job_id>
//   POST /api/callbacks/gpu/<job_id>   (backwards-compatible alias)
//
// Security invariants (T-0936 / D-0784):
//   - Authenticated ONLY by `Authorization: Bearer cbsec_<hex>` matched in
//     constant time against `gpu_jobs.callback_token_hash` for THAT exact
//     <job_id>. Never accepts cookies, session tokens, or $ARKT, and cbsec_*
//     tokens are never accepted on any other route.
//   - Body capped at gpu.CallbackBodyLimitBytes (64 KiB).
//   - Runs before same-origin checks so remote clusters (Inspire, Slurm, K8s)
//     can `curl -sf -X POST` directly without browser Origin headers.

import (
	"io"
	"net/http"
	"regexp"
	"strings"

	gpuapi "arkstudio/go/internal/api/gpu"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/gpu"
)

var reQueueCallbackPath = regexp.MustCompile(`\A/api/callbacks/(?:queue|gpu)/((?:gpu|job)_[A-Za-z0-9_-]{1,64})\z`)

func isQueueCallbackPath(path string) bool {
	return reQueueCallbackPath.MatchString(path)
}

func callbackBearerToken(r *http.Request) string {
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// queueCallbackPost handles POST /api/callbacks/(queue|gpu)/<job_id> inside
// postBeforeOrigin, independent of user cookies / $ARKT / project scope.
func (c *reqCtx) queueCallbackPost(path string) (bool, error) {
	m := reQueueCallbackPath.FindStringSubmatch(path)
	if m == nil {
		return false, nil
	}
	jobID := m[1]
	rawToken := callbackBearerToken(c.r)
	if !strings.HasPrefix(rawToken, gpu.CallbackTokenPrefix) {
		return true, apiErr(403, "Invalid or missing callback token.", gpu.CodeCallbackUnauthorized)
	}
	limited := io.LimitReader(c.r.Body, gpu.CallbackBodyLimitBytes+1)
	rawBody, err := io.ReadAll(limited)
	if err != nil {
		return true, apiErr(400, "Could not read callback request body.", "BAD_REQUEST")
	}
	if len(rawBody) > gpu.CallbackBodyLimitBytes {
		return true, apiErr(413, "Callback request body exceeds 64 KiB limit.", "PAYLOAD_TOO_LARGE")
	}
	var body *pyjson.Object
	if len(strings.TrimSpace(string(rawBody))) == 0 {
		body = pyjson.NewObject()
	} else {
		obj, ok := pyjson.LoadsObject(string(rawBody))
		if !ok || obj == nil {
			return true, apiErr(400, "Callback request body must be a JSON object.", "BAD_REQUEST")
		}
		body = obj
	}
	out, err := c.app.gpu().QueueApplyCallback(jobID, rawToken, body)
	if err != nil {
		return true, gpuapi.Err(err)
	}
	c.ok(out)
	return true, nil
}
