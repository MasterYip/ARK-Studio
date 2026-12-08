// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"errors"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/pyerr"
	"arkstudio/go/internal/store"
)

func isSearchMode(body *pyjson.Object) bool {
	if body == nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(orEmptyStr(body.Value("mode"))), "search")
}

func searchQueryFromBody(body *pyjson.Object) string {
	if body == nil {
		return ""
	}
	return strings.TrimSpace(orEmptyStr(body.Value("query")))
}

func orEmptyStr(v any) string {
	if pyjson.Truthy(v) {
		return pyjson.Str(v)
	}
	return ""
}

func isValueOrStore(err error) bool {
	var ve *pyerr.ValueError
	var se *store.Error
	return errors.As(err, &ve) || errors.As(err, &se)
}
