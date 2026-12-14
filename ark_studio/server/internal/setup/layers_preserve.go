// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package setup

import (
	"strings"

	"arkstudio/go/internal/compat/pyjson"
)

func canonicalResourceKind(item *obj) string {
	if item == nil {
		return ""
	}
	kind := strings.ReplaceAll(lower(text(or(get(item, "kind"), get(item, "type")), 40)), "-", "_")
	for _, k := range Kinds {
		if KindFields[k] == kind {
			return k
		}
	}
	return kind
}

func cloneJSONValue(v any) any {
	switch x := v.(type) {
	case *obj:
		return cloneJSONObject(x)
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = cloneJSONValue(item)
		}
		return out
	default:
		return v
	}
}

func cloneJSONObject(o *obj) *obj {
	if o == nil {
		return nil
	}
	out := pyjson.NewObject()
	for _, k := range o.Keys() {
		out.Set(k, cloneJSONValue(o.Value(k)))
	}
	return out
}

// mergeResourcePreserving merges an incoming resource update onto an existing
// resource entry in the same layer without wiping unpassed extension fields
// such as details.
//
// Rules:
//   - If incoming has no matching prev entry, incoming is returned unchanged.
//   - If incoming omits the "details" key (absent from the object) and keeps
//     the same canonical kind, prev.details is cloned and preserved (with any
//     incoming flat detail keys overlaid on top).
//   - If incoming explicitly includes the "details" key (including {}, null,
//     or ""), prev.details is NOT preserved so callers can replace or clear it.
//   - Other top-level keys on prev (such as name, purpose, owner, or future
//     extension fields) are preserved when absent from incoming, but never
//     override explicitly passed keys.
func mergeResourcePreserving(prev, incoming *obj) *obj {
	if prev == nil || incoming == nil {
		return incoming
	}
	out := incoming.Copy()
	prevKind := canonicalResourceKind(prev)
	inKind := canonicalResourceKind(incoming)
	sameKind := prevKind != "" && prevKind == inKind

	rawDetails, hasDetails := incoming.Get("details")
	if !hasDetails {
		if sameKind {
			if prevDetails := mapOf(prev.Value("details")); prevDetails != nil {
				mergedDetails := cloneJSONObject(prevDetails)
				for _, k := range incoming.Keys() {
					if k == "id" || k == "kind" || k == "type" || in(k, metaKeys) {
						continue
					}
					v := incoming.Value(k)
					out.Delete(k)
					if k == "subkind" {
						mergedDetails.Set("kind", cloneJSONValue(v))
						continue
					}
					if k == "access" {
						if _, isList := v.([]any); isList {
							continue
						}
					}
					mergedDetails.Set(k, cloneJSONValue(v))
				}
				out.Set("details", mergedDetails)
			}
		}
	} else if rawDetails == nil {
		out.Set("details", pyjson.NewObject())
	} else if s, isStr := rawDetails.(string); isStr && strings.TrimSpace(s) == "" {
		out.Set("details", pyjson.NewObject())
	}

	explicitDetails := mapOf(rawDetails)
	hasIncomingDetailPurpose := hasDetails && explicitDetails != nil &&
		(pyjson.Truthy(explicitDetails.Value("purpose")) || pyjson.Truthy(explicitDetails.Value("note")))

	for _, k := range prev.Keys() {
		if k == "id" || k == "kind" || k == "type" || k == "details" || out.Has(k) {
			continue
		}
		if k == "purpose" && hasIncomingDetailPurpose {
			continue
		}
		out.Set(k, cloneJSONValue(prev.Value(k)))
	}
	return out
}
