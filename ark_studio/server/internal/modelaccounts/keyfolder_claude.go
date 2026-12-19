// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// Claude Code key folders (T-0735, D-0599): the folder's settings.json env
// key, as the API-key code paths use it.  An auth token
// (ANTHROPIC_AUTH_TOKEN) is sent as Authorization: Bearer, an API key
// (ANTHROPIC_API_KEY) as x-api-key; the model list is discover's anthropic
// branch, GET {base}/v1/models with anthropic-version.

import "arkstudio/go/internal/providers"

// claudeFolderKey is the key, its KeyKind and the relay base URL of a
// Claude Code folder ("" key when it is not a key folder).
func claudeFolderKey(dir string) (key, kind, base string) {
	key, kind, base = providers.ClaudeFolderKey(dir)
	switch kind {
	case providers.ClaudeKeyAuthToken:
		return key, KeyKindAuthToken, base
	case providers.ClaudeKeyAPIKey:
		return key, KeyKindAPIKey, base
	}
	return "", "", ""
}
