// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package autoapprove

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// FileName is the per-project state file persisted inside the project folder.
const FileName = "auto_approval.json"

// ErrNotFound is returned when a preference or record ID does not exist.
var ErrNotFound = errors.New("not found")

// State is the serialized per-project auto-approval file payload.
// Since T-0663, Config & Preferences live per user in PersonalState (org.sqlite3),
// while per-project auto_approval.json holds ProjectPolicy and audit Records
// (legacy Config/Preferences fields are preserved read-only for compatibility).
type State struct {
	ProjectPolicy *ProjectPolicy `json:"project_policy,omitempty"`
	Config        Config         `json:"config"`
	Preferences   []Preference   `json:"preferences"`
	Records       []Record       `json:"records"`
}

// EffectiveProjectPolicy returns the project's policy, defaulting to Enabled=true.
func (st State) EffectiveProjectPolicy() ProjectPolicy {
	if st.ProjectPolicy == nil {
		return DefaultProjectPolicy()
	}
	return *st.ProjectPolicy
}

// DefaultPersonalState returns a safe initialized PersonalState.
func DefaultPersonalState() PersonalState {
	return PersonalState{
		Config:      DefaultConfig(),
		Preferences: []Preference{},
	}
}

// DecodePersonalState parses JSON into a normalized PersonalState.
func DecodePersonalState(raw string) (PersonalState, error) {
	st := DefaultPersonalState()
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		return st, nil
	}
	if err := json.Unmarshal([]byte(trimmed), &st); err != nil {
		return st, err
	}
	st.Config = NormalizeConfig(st.Config)
	if st.Preferences == nil {
		st.Preferences = []Preference{}
	}
	return st, nil
}

// EncodePersonalState serializes a normalized PersonalState to JSON.
func EncodePersonalState(st PersonalState) (string, error) {
	st.Config = NormalizeConfig(st.Config)
	if st.Preferences == nil {
		st.Preferences = []Preference{}
	}
	if len(st.Preferences) > MaxPreferences {
		st.Preferences = st.Preferences[:MaxPreferences]
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// AddPersonalPreference prepends a new normalized preference rule to st.
func AddPersonalPreference(st *PersonalState, pref Preference) Preference {
	now := utcNow()
	pref.ID = newID("pref")
	pref.Polarity = normalizePolarity(pref.Polarity)
	pref.RuleText = strings.TrimSpace(pref.RuleText)
	pref.SourceUID = strings.TrimSpace(pref.SourceUID)
	pref.Match.UnitType = strings.TrimSpace(pref.Match.UnitType)
	pref.Match.ReviewKind = strings.TrimSpace(pref.Match.ReviewKind)
	pref.Match.Branches = cleanUnique(pref.Match.Branches)
	pref.Match.Tags = cleanUnique(pref.Match.Tags)
	pref.CreatedAt = now
	pref.UpdatedAt = now
	st.Preferences = append([]Preference{pref}, st.Preferences...)
	if len(st.Preferences) > MaxPreferences {
		st.Preferences = st.Preferences[:MaxPreferences]
	}
	return pref
}

// PatchPersonalPreference updates an existing preference rule in st by ID.
func PatchPersonalPreference(st *PersonalState, id string, patch func(*Preference)) (Preference, error) {
	for i := range st.Preferences {
		if st.Preferences[i].ID == id {
			patch(&st.Preferences[i])
			st.Preferences[i].Polarity = normalizePolarity(st.Preferences[i].Polarity)
			st.Preferences[i].RuleText = strings.TrimSpace(st.Preferences[i].RuleText)
			st.Preferences[i].Match.Branches = cleanUnique(st.Preferences[i].Match.Branches)
			st.Preferences[i].Match.Tags = cleanUnique(st.Preferences[i].Match.Tags)
			st.Preferences[i].UpdatedAt = utcNow()
			return st.Preferences[i], nil
		}
	}
	return Preference{}, ErrNotFound
}

// RemovePersonalPreference deletes a preference rule in st by ID.
func RemovePersonalPreference(st *PersonalState, id string) error {
	for i := range st.Preferences {
		if st.Preferences[i].ID == id {
			st.Preferences = append(st.Preferences[:i], st.Preferences[i+1:]...)
			return nil
		}
	}
	return ErrNotFound
}

// IncrementPersonalPreferenceHits increments hit counts for matched rule IDs.
func IncrementPersonalPreferenceHits(st *PersonalState, ids []string) bool {
	if len(ids) == 0 {
		return false
	}
	hitSet := map[string]bool{}
	for _, id := range ids {
		hitSet[id] = true
	}
	changed := false
	for i := range st.Preferences {
		if hitSet[st.Preferences[i].ID] {
			st.Preferences[i].Hits++
			changed = true
		}
	}
	return changed
}

// Store manages thread-safe atomic persistence of <project>/auto_approval.json
// per project directory.
type Store struct {
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

// NewStore returns a new per-project auto-approval Store.
func NewStore() *Store {
	return &Store{locks: map[string]*sync.Mutex{}}
}

func (s *Store) lockFor(projectDir string) *sync.Mutex {
	key := filepath.Clean(projectDir)
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.locks[key]
	if !ok {
		m = &sync.Mutex{}
		s.locks[key] = m
	}
	return m
}

func statePath(projectDir string) string {
	return filepath.Join(projectDir, FileName)
}

func readStateUnlocked(projectDir string) (State, error) {
	st := State{
		Config:      DefaultConfig(),
		Preferences: []Preference{},
		Records:     []Record{},
	}
	raw, err := os.ReadFile(statePath(projectDir))
	if err != nil {
		if os.IsNotExist(err) {
			return st, nil
		}
		return st, err
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return st, err
	}
	st.Config = NormalizeConfig(st.Config)
	if st.Preferences == nil {
		st.Preferences = []Preference{}
	}
	if st.Records == nil {
		st.Records = []Record{}
	}
	return st, nil
}

func writeStateUnlocked(projectDir string, st State) error {
	st.Config = NormalizeConfig(st.Config)
	if len(st.Preferences) > MaxPreferences {
		st.Preferences = st.Preferences[:MaxPreferences]
	}
	if len(st.Records) > MaxRecords {
		st.Records = st.Records[:MaxRecords]
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	p := statePath(projectDir)
	tmp := p + ".tmp." + newID("w")
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// Load returns a copy of the project's auto-approval state.
func (s *Store) Load(projectDir string) (State, error) {
	m := s.lockFor(projectDir)
	m.Lock()
	defer m.Unlock()
	return readStateUnlocked(projectDir)
}

// Mutate reads, mutates, and atomically writes the project's state.
func (s *Store) Mutate(projectDir string, fn func(*State) error) (State, error) {
	m := s.lockFor(projectDir)
	m.Lock()
	defer m.Unlock()
	st, err := readStateUnlocked(projectDir)
	if err != nil {
		return st, err
	}
	if err := fn(&st); err != nil {
		return st, err
	}
	if err := writeStateUnlocked(projectDir, st); err != nil {
		return st, err
	}
	return st, nil
}

// ProjectEnabled reports whether personal auto-approval is allowed in projectDir.
func (s *Store) ProjectEnabled(projectDir string) bool {
	st, err := s.Load(projectDir)
	if err != nil {
		return true
	}
	return st.EffectiveProjectPolicy().Enabled
}

// SetProjectEnabled updates the per-project team guardrail (CapManageProject).
func (s *Store) SetProjectEnabled(projectDir string, enabled bool) (ProjectPolicy, error) {
	var out ProjectPolicy
	_, err := s.Mutate(projectDir, func(st *State) error {
		pol := ProjectPolicy{Enabled: enabled}
		st.ProjectPolicy = &pol
		out = pol
		return nil
	})
	return out, err
}

// UpdateConfig merges partial config updates and persists.
func (s *Store) UpdateConfig(projectDir string, patch func(*Config)) (Config, error) {
	st, err := s.Mutate(projectDir, func(st *State) error {
		patch(&st.Config)
		st.Config = NormalizeConfig(st.Config)
		return nil
	})
	return st.Config, err
}

// ResetConsecutiveAuto resets the anti-runaway counter when a human reviews or
// overrides an item.
func (s *Store) ResetConsecutiveAuto(projectDir string) {
	_, _ = s.Mutate(projectDir, func(st *State) error {
		if st.Config.ConsecutiveAuto == 0 {
			return nil
		}
		st.Config.ConsecutiveAuto = 0
		return nil
	})
}

// CreatePreference adds a new preference rule at the head of the list.
func (s *Store) CreatePreference(projectDir string, pref Preference) (Preference, []Preference, error) {
	now := utcNow()
	pref.ID = newID("pref")
	pref.Polarity = normalizePolarity(pref.Polarity)
	pref.RuleText = strings.TrimSpace(pref.RuleText)
	pref.SourceUID = strings.TrimSpace(pref.SourceUID)
	pref.Match.UnitType = strings.TrimSpace(pref.Match.UnitType)
	pref.Match.ReviewKind = strings.TrimSpace(pref.Match.ReviewKind)
	pref.Match.Branches = cleanUnique(pref.Match.Branches)
	pref.Match.Tags = cleanUnique(pref.Match.Tags)
	pref.CreatedAt = now
	pref.UpdatedAt = now
	st, err := s.Mutate(projectDir, func(st *State) error {
		st.Preferences = append([]Preference{pref}, st.Preferences...)
		return nil
	})
	return pref, st.Preferences, err
}

// UpdatePreference updates an existing preference rule by ID.
func (s *Store) UpdatePreference(projectDir, id string, patch func(*Preference)) (Preference, []Preference, error) {
	var updated Preference
	st, err := s.Mutate(projectDir, func(st *State) error {
		for i := range st.Preferences {
			if st.Preferences[i].ID == id {
				patch(&st.Preferences[i])
				st.Preferences[i].Polarity = normalizePolarity(st.Preferences[i].Polarity)
				st.Preferences[i].RuleText = strings.TrimSpace(st.Preferences[i].RuleText)
				st.Preferences[i].Match.Branches = cleanUnique(st.Preferences[i].Match.Branches)
				st.Preferences[i].Match.Tags = cleanUnique(st.Preferences[i].Match.Tags)
				st.Preferences[i].UpdatedAt = utcNow()
				updated = st.Preferences[i]
				return nil
			}
		}
		return ErrNotFound
	})
	return updated, st.Preferences, err
}

// DeletePreference removes a preference rule by ID.
func (s *Store) DeletePreference(projectDir, id string) ([]Preference, error) {
	st, err := s.Mutate(projectDir, func(st *State) error {
		for i := range st.Preferences {
			if st.Preferences[i].ID == id {
				st.Preferences = append(st.Preferences[:i], st.Preferences[i+1:]...)
				return nil
			}
		}
		return ErrNotFound
	})
	return st.Preferences, err
}

// UpsertRecord stores or replaces an active pending/shadow record for the same
// targetRef or prepends a new record, and increments matched preference hits.
func (s *Store) UpsertRecord(projectDir string, rec Record) (Record, error) {
	now := utcNow()
	if rec.ID == "" {
		rec.ID = newID("aa")
	}
	if rec.CreatedAt == "" {
		rec.CreatedAt = now
	}
	rec.UpdatedAt = now
	_, err := s.Mutate(projectDir, func(st *State) error {
		// Increment hit counters on matched preferences.
		if len(rec.MatchedPrefIDs) > 0 {
			hitSet := map[string]bool{}
			for _, id := range rec.MatchedPrefIDs {
				hitSet[id] = true
			}
			for i := range st.Preferences {
				if hitSet[st.Preferences[i].ID] {
					st.Preferences[i].Hits++
				}
			}
		}
		// Replace an existing non-terminal record for the same (owner_user, targetRef) to avoid duplicates.
		for i := range st.Records {
			if st.Records[i].TargetRef == rec.TargetRef &&
				strings.EqualFold(strings.TrimSpace(st.Records[i].OwnerUser), strings.TrimSpace(rec.OwnerUser)) &&
				(st.Records[i].Status == StatusShadow || st.Records[i].Status == StatusPendingCooldown) {
				rec.ID = st.Records[i].ID
				rec.CreatedAt = st.Records[i].CreatedAt
				st.Records[i] = rec
				return nil
			}
		}
		st.Records = append([]Record{rec}, st.Records...)
		return nil
	})
	return rec, err
}

// UpdateRecord mutates an existing record by ID.
func (s *Store) UpdateRecord(projectDir, id string, fn func(*State, *Record) error) (Record, error) {
	var out Record
	_, err := s.Mutate(projectDir, func(st *State) error {
		for i := range st.Records {
			if st.Records[i].ID == id {
				if err := fn(st, &st.Records[i]); err != nil {
					return err
				}
				st.Records[i].UpdatedAt = utcNow()
				out = st.Records[i]
				return nil
			}
		}
		return ErrNotFound
	})
	return out, err
}

// GetRecord looks up one record by ID.
func (s *Store) GetRecord(projectDir, id string) (Record, error) {
	st, err := s.Load(projectDir)
	if err != nil {
		return Record{}, err
	}
	for _, r := range st.Records {
		if r.ID == id {
			return r, nil
		}
	}
	return Record{}, ErrNotFound
}

// ClearStaleActiveRecords removes active StatusShadow records and cancels
// StatusPendingCooldown records for targetRef whose effective review kind no
// longer matches allowedKind (or all active ones when allowedKind == "").
// Audit records (executed, undone, cancelled) are never modified (T-1060).
func (s *Store) ClearStaleActiveRecords(projectDir, targetRef, allowedKind string) ([]string, error) {
	ref := strings.TrimSpace(targetRef)
	if ref == "" {
		return nil, nil
	}
	want := strings.ToLower(strings.TrimSpace(allowedKind))
	now := utcNow()
	var cancelledIDs []string
	changed := false
	_, err := s.Mutate(projectDir, func(st *State) error {
		kept := make([]Record, 0, len(st.Records))
		for _, r := range st.Records {
			if r.TargetRef != ref || (r.Status != StatusShadow && r.Status != StatusPendingCooldown) {
				kept = append(kept, r)
				continue
			}
			recKind := EffectiveReviewKind(Candidate{
				TargetKind: r.TargetKind,
				UnitType:   r.UnitType,
				ReviewKind: r.ReviewKind,
			})
			if want != "" && recKind == want {
				kept = append(kept, r)
				continue
			}
			changed = true
			if r.Status == StatusShadow {
				continue
			}
			r.Status = StatusCancelled
			r.CancelledAt = now
			r.UpdatedAt = now
			r.Rationale = "目标节点已离开该审阅阶段，旧阶段冷静期任务已自动取消。"
			cancelledIDs = append(cancelledIDs, r.ID)
			kept = append(kept, r)
		}
		if !changed {
			return nil
		}
		st.Records = kept
		return nil
	})
	if err != nil {
		return nil, err
	}
	return cancelledIDs, nil
}

func normalizePolarity(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), PolarityNegative) {
		return PolarityNegative
	}
	return PolarityPositive
}

func utcNow() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func newID(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}
