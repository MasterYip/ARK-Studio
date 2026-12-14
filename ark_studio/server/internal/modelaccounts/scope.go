// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

import (
	"strings"

	"arkstudio/go/internal/org"
)

// Account scopes:
//   - "server":   legacy / server-wide pool (org admin managed, filtered by Members/Projects)
//   - "project":  shared across all members of ProjectID
//   - "personal": private to OwnerUserID, global across all projects
const (
	ScopeServer   = "server"
	ScopeProject  = "project"
	ScopePersonal = "personal"
)

// EffectiveScope returns the normalized scope of a (legacy empty scope -> "server").
func (a Account) EffectiveScope() string {
	switch strings.ToLower(strings.TrimSpace(a.Scope)) {
	case ScopePersonal:
		return ScopePersonal
	case ScopeProject:
		return ScopeProject
	case ScopeServer:
		return ScopeServer
	default:
		if strings.TrimSpace(a.OwnerUserID) != "" {
			return ScopePersonal
		}
		return ScopeServer
	}
}

func normalizeScope(a Account) (Account, error) {
	raw := strings.ToLower(strings.TrimSpace(a.Scope))
	a.OwnerUserID = strings.TrimSpace(a.OwnerUserID)
	a.ProjectID = strings.TrimSpace(a.ProjectID)
	switch raw {
	case "":
		if a.OwnerUserID != "" {
			a.Scope = ScopePersonal
		} else {
			a.Scope = ScopeServer
		}
	case ScopeServer, ScopeProject, ScopePersonal:
		a.Scope = raw
	default:
		return a, errf(400, "MODEL_ACCOUNT_SCOPE", "Scope must be server, project or personal.")
	}
	switch a.Scope {
	case ScopePersonal:
		if a.OwnerUserID == "" {
			return a, errf(400, "MODEL_ACCOUNT_OWNER", "Personal model accounts require an owner.")
		}
		a.ProjectID = ""
		a.AllMembers = false
		a.Members = nil
		a.AllProjects = true
		a.Projects = nil
	case ScopeProject:
		if a.ProjectID == "" {
			return a, errf(400, "MODEL_ACCOUNT_PROJECT", "Project model accounts require a project.")
		}
		a.OwnerUserID = ""
		a.AllMembers = true
		a.Members = nil
		a.AllProjects = false
		a.Projects = []string{a.ProjectID}
	case ScopeServer:
		a.OwnerUserID = ""
		a.ProjectID = ""
	}
	return a, nil
}

func apiKeyAAD(accountID, ownerUserID string) string {
	return "model_account:" + strings.TrimSpace(accountID) + ":" + strings.TrimSpace(ownerUserID)
}

// KeyHint returns a non-secret masked hint for an API key.
func KeyHint(plaintext string) string {
	s := strings.TrimSpace(plaintext)
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) < 8 {
		return "****"
	}
	return "..." + string(r[len(r)-4:])
}

// SealAPIKey encrypts a plaintext API key for storage on Account.APIKeySealed
// using the server's SecretBox (org.SealSecret).
func SealAPIKey(accountID, ownerUserID, plaintext string) (string, string, error) {
	s := strings.TrimSpace(plaintext)
	if s == "" {
		return "", "", nil
	}
	sealed, err := org.SealSecret(s, apiKeyAAD(accountID, ownerUserID))
	if err != nil {
		return "", "", errf(500, "SECRET_SEAL_FAILED", "Could not encrypt the API key: %v", err)
	}
	return sealed, KeyHint(s), nil
}

// OpenAPIKey decrypts Account.APIKeySealed ("" when unset).
func OpenAPIKey(a Account) (string, error) {
	if strings.TrimSpace(a.APIKeySealed) == "" {
		return "", nil
	}
	plain, err := org.OpenSecret(a.APIKeySealed, apiKeyAAD(a.ID, a.OwnerUserID))
	if err != nil {
		return "", errf(500, "SECRET_OPEN_FAILED", "Could not decrypt the stored API key for %s.", a.Label)
	}
	return strings.TrimSpace(plain), nil
}

// ResolveAPIKey returns the runtime key value of an API-key account: its sealed
// stored key when present, otherwise getenv(a.KeyEnv).
func ResolveAPIKey(a Account, getenv func(string) string) (string, error) {
	if strings.TrimSpace(a.APIKeySealed) != "" {
		return OpenAPIKey(a)
	}
	if getenv == nil || strings.TrimSpace(a.KeyEnv) == "" {
		return "", nil
	}
	return strings.TrimSpace(getenv(a.KeyEnv)), nil
}

// AllowedFor reports whether userID/username may use account a in projectID.
//   - personal: strictly owner-only (never shared, even with org admins), global across all projects.
//   - project:  shared for all members of a.ProjectID.
//   - server:   legacy / server-wide filtering by AllMembers/Members and AllProjects/Projects.
func AllowedFor(a Account, userID, username, projectID string, admin, local bool) bool {
	switch a.EffectiveScope() {
	case ScopePersonal:
		if a.OwnerUserID == "" {
			return false
		}
		if userID != "" && a.OwnerUserID == userID {
			return true
		}
		if username != "" && strings.EqualFold(a.OwnerUserID, username) {
			return true
		}
		if local && userID == "" && username == "" && a.OwnerUserID == org.LocalUsername {
			return true
		}
		return false
	case ScopeProject:
		if a.ProjectID == "" {
			return false
		}
		if projectID == "" {
			return local
		}
		return a.ProjectID == projectID
	default:
		if local {
			return true
		}
		member := a.AllMembers || admin
		for _, m := range a.Members {
			member = member || (username != "" && strings.EqualFold(m, username))
		}
		project := a.AllProjects
		for _, p := range a.Projects {
			project = project || p == projectID
		}
		return member && project
	}
}

// PersonalDefault returns ownerUserID's personal default account id for harness.
func (d Data) PersonalDefault(ownerUserID, harness string) string {
	if ownerUserID == "" {
		return ""
	}
	return d.PersonalDefaults[ownerUserID][harness]
}

// PrefersPersonal reports whether ownerUserID prefers their personal default
// over the project's shared default (defaults to true unless explicitly set false).
func (d Data) PrefersPersonal(ownerUserID string) bool {
	if ownerUserID == "" || d.PersonalPrefer == nil {
		return true
	}
	v, ok := d.PersonalPrefer[ownerUserID]
	if !ok {
		return true
	}
	return v
}

// FirstPersonalFor returns the first personal account owned by ownerUserID for harness.
func (d Data) FirstPersonalFor(ownerUserID, harness string) string {
	if ownerUserID == "" {
		return ""
	}
	for _, a := range d.Accounts {
		if a.EffectiveScope() == ScopePersonal && a.OwnerUserID == ownerUserID && a.Harness == harness {
			return a.ID
		}
	}
	return ""
}

// Default resolution reasons reported by ResolveDefaultReason.
const (
	ReasonPersonalDefault  = "personal_default"
	ReasonProjectDefault   = "project_default"
	ReasonPersonalFallback = "personal_fallback"
	ReasonAutoPick         = "auto_pick"
	ReasonServerEnv        = "server_env"
	ReasonNone             = "none"
)

// ResolveDefault implements the unified 2-tier default precedence when no
// explicit session selection was passed:
//
//	personal default (when user prefers personal, or matching personal account)
//	  > project shared default
//	  > personal default / matching personal account (fallback when project has none)
//
// There is no server level (D-0390): "" when neither tier names one.
func (d Data) ResolveDefault(ownerUserID, projectID, harness string) string {
	id, _ := d.ResolveDefaultReason(ownerUserID, projectID, harness)
	return id
}

// ResolveDefaultReason returns the same account id as ResolveDefault along with
// which tier resolved it ("personal_default", "project_default",
// "personal_fallback", or "" when neither tier names one).
func (d Data) ResolveDefaultReason(ownerUserID, projectID, harness string) (string, string) {
	personalDef := d.PersonalDefault(ownerUserID, harness)
	explicitPrefer, hasPrefer := d.PersonalPrefer[ownerUserID]
	prefersPersonal := !hasPrefer || explicitPrefer

	if prefersPersonal {
		if personalDef != "" && personalDef != AccountServer {
			return personalDef, ReasonPersonalDefault
		}
		if hasPrefer && explicitPrefer {
			if id := d.FirstPersonalFor(ownerUserID, harness); id != "" {
				return id, ReasonPersonalFallback
			}
		}
	}
	if projectID != "" {
		if id := d.Default(projectID, harness); id != "" {
			return id, ReasonProjectDefault
		}
	}
	if personalDef != "" && personalDef != AccountServer {
		return personalDef, ReasonPersonalFallback
	}
	if id := d.FirstPersonalFor(ownerUserID, harness); id != "" {
		return id, ReasonPersonalFallback
	}
	return "", ""
}

func (d *Data) forgetPersonal(id string) {
	for uid, byHarness := range d.PersonalDefaults {
		for h, v := range byHarness {
			if v == id {
				delete(byHarness, h)
			}
		}
		if len(byHarness) == 0 {
			delete(d.PersonalDefaults, uid)
		}
	}
	if len(d.PersonalDefaults) == 0 {
		d.PersonalDefaults = nil
	}
}
