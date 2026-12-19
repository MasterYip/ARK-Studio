// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

// Go only (T-0754, D-0638): the project's roadmap, the few turning points of
// the research drawn by the "Roadmap" graph layout (web/js/graph-roadmap.js).
// It is one document, not units: questions (lanes) and points, each pointing
// at the units it comes from.  Its suggested size grows with the project
// (roadmapBudget); past it a write still succeeds and gets warnings, past the
// hard ceilings it is refused.  Every write adds a revision; the newest one
// is current.  The table is created on first use like project_media.
//
// A topic or a line may keep a roadmap of its own (scope, T-0772); one
// without shows the part of the project's that comes from its units.

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sqlitedb"
)

const (
	// Hard ceilings.  The web layout takes under 10 ms at 40 lanes, 500
	// points and 6 side branches (2026-12-18); readability is what the
	// per-project budget guards.
	RoadmapMaxLanes    = 40
	RoadmapMaxPoints   = 500
	RoadmapMaxBranches = 6
	// A label is drawn in up to four short lines: CJK characters count 1,
	// ASCII ones roadmapASCIIWidth.
	roadmapLabelWidth = 30
	roadmapASCIIWidth = 0.56
	roadmapKeep       = 100
	roadmapHops       = 3  // links followed to confirm a connection
	roadmapHubLinks   = 25 // a unit with more links connects everything
)

const roadmapSchema = `CREATE TABLE IF NOT EXISTS project_roadmap(
  revision INTEGER PRIMARY KEY AUTOINCREMENT,
  doc TEXT NOT NULL,
  created_by TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  scope TEXT NOT NULL DEFAULT ''
)`

var (
	roadmapKinds = map[string]bool{"start": true, "ok": true, "fail": true, "turn": true}
	roadmapIDRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)
)

// ErrRoadmapStale: the roadmap changed since the revision the writer read.
var ErrRoadmapStale = storeErr("the roadmap changed since base_revision; read it again and reapply your change")

func labelWidth(text string) float64 {
	w := 0.0
	for _, r := range text {
		if r < 0x80 {
			w += roadmapASCIIWidth
		} else {
			w++
		}
	}
	return w
}

func roadmapList(doc *pyjson.Object, key string, max int) ([]*pyjson.Object, error) {
	raw, ok := doc.Value(key).([]any)
	if !ok || len(raw) == 0 {
		return nil, storeErr("%s must be a list with at least one item", key)
	}
	if len(raw) > max {
		return nil, storeErr("%s: at most %d (got %d); merge or drop the least important ones", key, max, len(raw))
	}
	out := make([]*pyjson.Object, 0, len(raw))
	for i, v := range raw {
		o, ok := v.(*pyjson.Object)
		if !ok {
			return nil, storeErr("%s[%d] must be an object", key, i)
		}
		out = append(out, o)
	}
	return out, nil
}

func roadmapID(o *pyjson.Object, where string, seen map[string]bool) (string, error) {
	id, _ := o.Value("id").(string)
	if !roadmapIDRe.MatchString(id) {
		return "", storeErr("%s: id must be 1 to 40 letters, digits, - or _", where)
	}
	if seen[id] {
		return "", storeErr("%s: id %s is used twice", where, id)
	}
	seen[id] = true
	return id, nil
}

func roadmapStrings(v any, field string) ([]string, error) {
	if v == nil {
		return nil, nil
	}
	raw, ok := v.([]any)
	if !ok {
		return nil, storeErr("%s must be a list of ids", field)
	}
	var out []string
	seen := map[string]bool{}
	for _, item := range raw {
		s, ok := item.(string)
		if !ok {
			return nil, storeErr("%s must be a list of ids", field)
		}
		if s = pytext.Strip(s); s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out, nil
}

func anyStrings(list []string) []any {
	out := make([]any, 0, len(list))
	for _, s := range list {
		out = append(out, s)
	}
	return out
}

// cleanRoadmap checks a roadmap document and returns it with known fields only.
func cleanRoadmap(doc *pyjson.Object) (*pyjson.Object, error) {
	goal, err := cleanTextField(doc.Value("goal"), "goal", 200, true)
	if err != nil {
		return nil, err
	}
	rawLanes, err := roadmapList(doc, "lanes", RoadmapMaxLanes)
	if err != nil {
		return nil, err
	}
	rawPoints, err := roadmapList(doc, "points", RoadmapMaxPoints)
	if err != nil {
		return nil, err
	}
	lanes, laneIDs := []any{}, map[string]bool{}
	for _, o := range rawLanes {
		id, err := roadmapID(o, "lane", laneIDs)
		if err != nil {
			return nil, err
		}
		lane := pyjson.NewObject("id", id)
		for _, f := range []struct {
			name     string
			max      int
			required bool
		}{{"name", 24, true}, {"question", 60, true}, {"now", 60, false}, {"next", 60, false}} {
			text, err := cleanTextField(o.Value(f.name), "lane "+id+": "+f.name, f.max, f.required)
			if err != nil {
				return nil, err
			}
			lane.Set(f.name, text)
		}
		lanes = append(lanes, lane)
	}
	type node struct {
		date string
		from []string
	}
	points, pointIDs, graph := []any{}, map[string]bool{}, map[string]node{}
	for _, o := range rawPoints {
		id, err := roadmapID(o, "point", pointIDs)
		if err != nil {
			return nil, err
		}
		at := "point " + id + ": "
		lane, _ := o.Value("lane").(string)
		if !laneIDs[lane] {
			return nil, storeErr("%sunknown lane %s", at, pyjson.Repr(o.Value("lane")))
		}
		kind, _ := o.Value("kind").(string)
		if !roadmapKinds[kind] {
			return nil, storeErr("%skind must be start, ok, fail or turn", at)
		}
		branch := int64(0)
		if v := o.Value("branch"); v != nil {
			n, ok := v.(int64)
			if !ok || n < 0 || n > RoadmapMaxBranches {
				return nil, storeErr("%sbranch must be 0 (the main line) to %d", at, RoadmapMaxBranches)
			}
			branch = n
		}
		day, err := cleanDate(o.Value("date"), at+"date")
		if err != nil {
			return nil, err
		}
		date, ok := day.(string)
		if !ok {
			return nil, storeErr("%sdate is required (YYYY-MM-DD)", at)
		}
		label, err := cleanTextField(o.Value("label"), at+"label", 60, true)
		if err != nil {
			return nil, err
		}
		if labelWidth(label) > roadmapLabelWidth {
			return nil, storeErr("%slabel is too long to draw: at most 30 Chinese characters or about 53 letters", at)
		}
		note, err := cleanTextField(o.Value("note"), at+"note", 600, false)
		if err != nil {
			return nil, err
		}
		sources, err := roadmapStrings(o.Value("sources"), at+"sources")
		if err != nil {
			return nil, err
		}
		if len(sources) == 0 || len(sources) > 8 {
			return nil, storeErr("%ssources must name 1 to 8 units", at)
		}
		from, err := roadmapStrings(o.Value("from"), at+"from")
		if err != nil {
			return nil, err
		}
		owner, _ := o.Value("owner").(bool)
		graph[id] = node{date, from}
		points = append(points, pyjson.NewObject("id", id, "lane", lane, "branch", branch, "date", date, "kind", kind,
			"label", label, "note", note, "owner", owner, "sources", anyStrings(sources), "from", anyStrings(from)))
	}
	// Connections run forward in time and never in a circle.
	state := map[string]int{}
	var visit func(id string) error
	visit = func(id string) error {
		state[id] = 1
		for _, p := range graph[id].from {
			prev, ok := graph[p]
			switch {
			case !ok:
				return storeErr("point %s: from names an unknown point %s", id, p)
			case prev.date > graph[id].date:
				return storeErr("point %s (%s) cannot come from %s (%s), which is later", id, graph[id].date, p, prev.date)
			case state[p] == 1:
				return storeErr("point %s: its connections form a circle", id)
			case state[p] == 0:
				if err := visit(p); err != nil {
					return err
				}
			}
		}
		state[id] = 2
		return nil
	}
	for _, o := range rawPoints {
		if id := o.Value("id").(string); state[id] == 0 {
			if err := visit(id); err != nil {
				return nil, err
			}
		}
	}
	return pyjson.NewObject("goal", goal, "lanes", lanes, "points", points), nil
}

// RoadmapBudget is the suggested size of this project's roadmap.  It grows
// with the square root of the project's evidence (experiments, decisions,
// questions and claims), so a large project gets more room without the
// picture growing as fast as the graph.  Measured on the production projects
// (2026-12-18): about 880 evidence units give 10 lanes, 59 points and 4 side
// branches; 350 give 6, 37 and 3; a new project 4, 12 and 2.
type RoadmapBudget struct {
	Evidence                int64
	Lanes, Points, Branches int
}

func roadmapBudget(evidence int64) RoadmapBudget {
	root := math.Sqrt(float64(evidence))
	clamp := func(v float64, lo, hi int) int {
		return min(max(int(math.Round(v)), lo), hi)
	}
	return RoadmapBudget{Evidence: evidence,
		Lanes:    clamp(root/3, 4, RoadmapMaxLanes),
		Points:   clamp(2*root, 12, RoadmapMaxPoints),
		Branches: clamp(1+root/10, 2, RoadmapMaxBranches)}
}

func (b RoadmapBudget) limits() *pyjson.Object {
	return pyjson.NewObject("lanes", int64(b.Lanes), "points", int64(b.Points), "branches", int64(b.Branches),
		"evidence", b.Evidence, "soft", true,
		"max", pyjson.NewObject("lanes", int64(RoadmapMaxLanes), "points", int64(RoadmapMaxPoints), "branches", int64(RoadmapMaxBranches)))
}

// warnings says where a (clean) roadmap is larger than the budget.
func (b RoadmapBudget) warnings(doc *pyjson.Object) []string {
	lanes, _ := doc.Value("lanes").([]any)
	points, _ := doc.Value("points").([]any)
	var out []string
	if len(lanes) > b.Lanes {
		out = append(out, fmt.Sprintf("%d lanes; about %d suit this project's size: merge questions that belong together", len(lanes), b.Lanes))
	}
	if len(points) > b.Points {
		out = append(out, fmt.Sprintf("%d points; about %d suit this project's size: keep the turning points, merge the minor steps", len(points), b.Points))
	}
	deepest := int64(0)
	for _, p := range points {
		if n, _ := p.(*pyjson.Object).Value("branch").(int64); n > deepest {
			deepest = n
		}
	}
	if deepest > int64(b.Branches) {
		out = append(out, fmt.Sprintf("side branch %d; up to %d suit this project's size", deepest, b.Branches))
	}
	return out
}

// roadmapTable creates the table, or adds the scope column to one made
// before roadmaps had scopes (its rows are the project's).
func roadmapTable(ctx context.Context, q sqlitedb.Querier) error {
	if _, err := q.ExecContext(ctx, roadmapSchema); err != nil {
		return err
	}
	cols, err := columns(ctx, q, "project_roadmap")
	if err != nil {
		return err
	}
	if !cols["scope"] {
		if _, err := q.ExecContext(ctx, "ALTER TABLE project_roadmap ADD COLUMN scope TEXT NOT NULL DEFAULT ''"); err != nil {
			return err
		}
	}
	_, err = q.ExecContext(ctx, "CREATE INDEX IF NOT EXISTS project_roadmap_scope ON project_roadmap(scope, revision)")
	return err
}

func latestRoadmap(ctx context.Context, q sqlitedb.Querier, scope string) (sqlitedb.Row, bool, error) {
	cols, err := columns(ctx, q, "project_roadmap")
	if err != nil || len(cols) == 0 {
		return sqlitedb.Row{}, false, err
	}
	if !cols["scope"] {
		if scope != "" {
			return sqlitedb.Row{}, false, nil
		}
		return sqlitedb.QueryOne(ctx, q, "SELECT * FROM project_roadmap ORDER BY revision DESC LIMIT 1")
	}
	return sqlitedb.QueryOne(ctx, q, "SELECT * FROM project_roadmap WHERE scope=? ORDER BY revision DESC LIMIT 1", scope)
}

// roadmapScope is where a roadmap belongs: the project (key ""), a topic
// (key "topic:<uid>", its members) or a line with the lines below it (key
// "line:<tag>", the units carrying those tags).
type roadmapScope struct {
	key     string
	what    string         // "topic" or "line", for messages
	members map[int64]bool // nil for the project
}

// RoadmapScopeHelp names the accepted scope values.
const RoadmapScopeHelp = "scope must be empty (the project), topic:<uid> or line:<line name or tag>"

func (s *Store) roadmapScopeIn(ctx context.Context, q sqlitedb.Querier, scope string) (roadmapScope, error) {
	scope = pytext.Strip(scope)
	if scope == "" || scope == "project" {
		return roadmapScope{}, nil
	}
	kind, ref, _ := strings.Cut(scope, ":")
	ref = pytext.Strip(ref)
	var ids []int64
	out := roadmapScope{what: kind, members: map[int64]bool{}}
	switch kind {
	case "topic":
		row, err := unitRow(ctx, q, ref)
		if err != nil {
			return out, err
		}
		if row.Str("type") != "topic" {
			return out, storeErr("%s is not a topic", row.Str("uid"))
		}
		members, _, err := s.resolveMembers(ctx, q, row)
		if err != nil {
			return out, err
		}
		for _, m := range members {
			ids = append(ids, m.id)
		}
		out.key = "topic:" + row.Str("uid")
	case "line":
		tag := s.BranchTag(ref)
		if tag == "" {
			return out, storeErr("not a line: %s", pyjson.Repr(ref))
		}
		var err error
		if ids, err = s.ruleIDs(ctx, q, pyjson.NewObject("tag_trees", []any{tag}), 0); err != nil {
			return out, err
		}
		out.key = "line:" + tag
	default:
		return out, storeErr("%s", RoadmapScopeHelp)
	}
	for _, id := range ids {
		out.members[id] = true
	}
	return out, nil
}

func roadmapEvidence(ctx context.Context, q sqlitedb.Querier, sc roadmapScope) (int64, error) {
	const evidence = "SELECT COUNT(*) AS n FROM units WHERE archived=0 AND type IN ('experiment','decision','question','claim')"
	if sc.members == nil {
		row, _, err := sqlitedb.QueryOne(ctx, q, evidence)
		return row.Int("n"), err
	}
	ids := make([]int64, 0, len(sc.members))
	for id := range sc.members {
		ids = append(ids, id)
	}
	total := int64(0)
	for off := 0; off < len(ids); off += topicSQLBatchSize {
		batch := sqlitedb.Args(ids[off:min(off+topicSQLBatchSize, len(ids))])
		row, _, err := sqlitedb.QueryOne(ctx, q, evidence+" AND id IN ("+sqlitedb.Marks(len(batch))+")", batch...)
		if err != nil {
			return 0, err
		}
		total += row.Int("n")
	}
	return total, nil
}

// RoadmapResult is a checked or saved roadmap: its revision (0 for a check)
// and where it is larger than the budget of its scope.
type RoadmapResult struct {
	Revision int64
	Scope    string
	Warnings []string
}

// checkRoadmapIn checks a clean roadmap against the stored one of its scope
// (base must be that scope's current revision) and the units it names;
// returns its warnings.  In a topic or line a source outside it is allowed
// and warned about.
func checkRoadmapIn(ctx context.Context, q sqlitedb.Querier, sc roadmapScope, clean *pyjson.Object, base int64) ([]string, error) {
	current := int64(0)
	if row, ok, err := latestRoadmap(ctx, q, sc.key); err != nil {
		return nil, err
	} else if ok {
		current = row.Int("revision")
	}
	if base != current {
		return nil, ErrRoadmapStale
	}
	var outside []string
	for _, p := range clean.Value("points").([]any) {
		point := p.(*pyjson.Object)
		for _, uid := range point.Value("sources").([]any) {
			row, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT id FROM units WHERE uid=? AND archived=0", uid)
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, storeErr("point %s: unit not found: %s", point.Value("id"), uid)
			}
			if sc.members != nil && !sc.members[row.Int("id")] {
				outside = append(outside, fmt.Sprintf("%s (point %s)", uid, point.Value("id")))
			}
		}
	}
	evidence, err := roadmapEvidence(ctx, q, sc)
	if err != nil {
		return nil, err
	}
	warnings := roadmapBudget(evidence).warnings(clean)
	if len(outside) > 0 {
		warnings = append(warnings, fmt.Sprintf("sources outside this %s: %s; keep them only when the step really belongs here", sc.what, strings.Join(outside, ", ")))
	}
	return warnings, nil
}

// CheckRoadmap runs every check of SaveRoadmap and stores nothing.
func (s *Store) CheckRoadmap(ctx context.Context, doc *pyjson.Object, base int64) (RoadmapResult, error) {
	return s.CheckScopedRoadmap(ctx, "", doc, base)
}

// CheckScopedRoadmap is CheckRoadmap for the roadmap of scope (see Roadmap).
func (s *Store) CheckScopedRoadmap(ctx context.Context, scope string, doc *pyjson.Object, base int64) (RoadmapResult, error) {
	clean, err := cleanRoadmap(doc)
	if err != nil {
		return RoadmapResult{}, err
	}
	var out RoadmapResult
	err = s.read(ctx, func(q sqlitedb.Querier) error {
		sc, err := s.roadmapScopeIn(ctx, q, scope)
		if err != nil {
			return err
		}
		out.Scope = sc.key
		out.Warnings, err = checkRoadmapIn(ctx, q, sc, clean, base)
		return err
	})
	return out, err
}

// SaveRoadmap checks doc and stores it as the project's new revision.  base
// is the revision the writer read (0: there was none).
func (s *Store) SaveRoadmap(ctx context.Context, doc *pyjson.Object, base int64, actor string) (RoadmapResult, error) {
	return s.SaveScopedRoadmap(ctx, "", doc, base, actor)
}

// SaveScopedRoadmap is SaveRoadmap for the roadmap of scope.  Revisions are
// numbered across scopes; base is the one this scope's read returned.
func (s *Store) SaveScopedRoadmap(ctx context.Context, scope string, doc *pyjson.Object, base int64, actor string) (RoadmapResult, error) {
	clean, err := cleanRoadmap(doc)
	if err != nil {
		return RoadmapResult{}, err
	}
	var out RoadmapResult
	err = s.write(ctx, func(w *wtx) error {
		w.units = []int64{}
		if err := roadmapTable(ctx, w.q); err != nil {
			return err
		}
		sc, err := s.roadmapScopeIn(ctx, w.q, scope)
		if err != nil {
			return err
		}
		warnings, err := checkRoadmapIn(ctx, w.q, sc, clean, base)
		if err != nil {
			return err
		}
		res, err := w.q.ExecContext(ctx, "INSERT INTO project_roadmap(doc,created_by,created_at,scope) VALUES(?,?,?,?)",
			string(pyjson.Dumps(clean)), actor, clock.UTCNow(), sc.key)
		if err != nil {
			return err
		}
		revision, err := res.LastInsertId()
		if err != nil {
			return err
		}
		out = RoadmapResult{Revision: revision, Scope: sc.key, Warnings: warnings}
		if _, err := w.q.ExecContext(ctx, `DELETE FROM project_roadmap WHERE scope=? AND revision NOT IN
			(SELECT revision FROM project_roadmap WHERE scope=? ORDER BY revision DESC LIMIT ?)`, sc.key, sc.key, roadmapKeep); err != nil {
			return err
		}
		detail := pyjson.NewObject("revision", revision, "points", int64(len(clean.Value("points").([]any))))
		if sc.key != "" {
			detail.Set("scope", sc.key)
		}
		return w.log(actor, "roadmap.update", nil, detail)
	})
	return out, err
}

// Roadmap reads the project's roadmap (ScopedRoadmap with scope "").
func (s *Store) Roadmap(ctx context.Context) (*pyjson.Object, error) {
	return s.ScopedRoadmap(ctx, "")
}

// ScopedRoadmap reads the roadmap of scope: "" the project, "topic:<uid>" or
// "line:<line>".  The reply is {scope, revision, roadmap, limits, warnings,
// own}; roadmap is nil when there is none.  limits is the scope's budget
// (soft) with the hard ceilings under "max".  A topic or line without its own
// roadmap gets the part of the project's that comes from its units: the
// points with a source among its members, their lanes, and each point's
// connections passed on through the points left out.  It then has own false,
// revision 0 (the base of a first save of its own) and project_revision.
// The project's reply lists the topics and lines with their own ("scoped").
// Each source gets its unit's title and whether it still exists, and each
// connection whether the project's links confirm it ("linked").
func (s *Store) ScopedRoadmap(ctx context.Context, scope string) (*pyjson.Object, error) {
	out := pyjson.NewObject("revision", int64(0), "roadmap", nil)
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		sc, err := s.roadmapScopeIn(ctx, q, scope)
		if err != nil {
			return err
		}
		out.Set("scope", sc.key)
		evidence, err := roadmapEvidence(ctx, q, sc)
		if err != nil {
			return err
		}
		budget := roadmapBudget(evidence)
		out.Set("limits", budget.limits())
		if sc.key == "" {
			scoped, err := roadmapScopes(ctx, q)
			if err != nil {
				return err
			}
			out.Set("scoped", scoped)
		}
		row, ok, err := latestRoadmap(ctx, q, sc.key)
		if err != nil {
			return err
		}
		own := ok
		if !ok && sc.key != "" {
			row, ok, err = latestRoadmap(ctx, q, "")
			if err != nil {
				return err
			}
		}
		out.Set("own", own)
		if !ok {
			return nil
		}
		doc, parsed := pyjson.LoadsObject(row.Str("doc"))
		if !parsed {
			return storeErr("the stored roadmap cannot be read")
		}
		if !own {
			out.Set("project_revision", row.Int("revision"))
			if doc, err = deriveRoadmap(ctx, q, doc, sc.members); err != nil || doc == nil {
				return err
			}
		} else if warnings := budget.warnings(doc); len(warnings) > 0 {
			out.Set("warnings", anyStrings(warnings))
		}
		if err := annotateRoadmap(ctx, q, doc); err != nil {
			return err
		}
		out.Set("roadmap", doc).Set("updated_by", row.Str("created_by")).Set("updated_at", row.Str("created_at"))
		if own {
			out.Set("revision", row.Int("revision"))
		}
		return nil
	})
	return out, err
}

// roadmapScopes lists the topics and lines with a roadmap of their own:
// [{scope, revision, updated_at}], newest first.
func roadmapScopes(ctx context.Context, q sqlitedb.Querier) ([]any, error) {
	cols, err := columns(ctx, q, "project_roadmap")
	if err != nil || !cols["scope"] {
		return []any{}, err
	}
	rows, err := sqlitedb.Query(ctx, q, `SELECT scope, MAX(revision) AS revision, MAX(created_at) AS updated_at
		FROM project_roadmap WHERE scope<>'' GROUP BY scope ORDER BY revision DESC`)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(rows))
	for _, r := range rows {
		out = append(out, pyjson.NewObject("scope", r.Str("scope"), "revision", r.Int("revision"), "updated_at", r.Str("updated_at")))
	}
	return out, nil
}

// deriveRoadmap is the part of the project's roadmap doc that comes from the
// members: nil when no point does.
func deriveRoadmap(ctx context.Context, q sqlitedb.Querier, doc *pyjson.Object, members map[int64]bool) (*pyjson.Object, error) {
	points, _ := doc.Value("points").([]any)
	byID := map[string]*pyjson.Object{}
	kept := map[string]bool{}
	ids := map[string]int64{}
	for _, p := range points {
		point := p.(*pyjson.Object)
		pid := point.Value("id").(string)
		byID[pid] = point
		for _, v := range point.Value("sources").([]any) {
			uid := v.(string)
			id, seen := ids[uid]
			if !seen {
				row, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT id FROM units WHERE uid=? AND archived=0", uid)
				if err != nil {
					return nil, err
				}
				if ok {
					id = row.Int("id")
				}
				ids[uid] = id
			}
			if id != 0 && members[id] {
				kept[pid] = true
			}
		}
	}
	if len(kept) == 0 {
		return nil, nil
	}
	// A kept point comes from the nearest kept points behind the ones left out.
	var reach func(id string, seen map[string]bool, out *[]any)
	reach = func(id string, seen map[string]bool, out *[]any) {
		if seen[id] {
			return
		}
		seen[id] = true
		if kept[id] {
			*out = append(*out, id)
			return
		}
		if p := byID[id]; p != nil {
			for _, v := range p.Value("from").([]any) {
				reach(v.(string), seen, out)
			}
		}
	}
	keptPoints, usedLanes := []any{}, map[string]bool{}
	for _, p := range points {
		point := p.(*pyjson.Object)
		pid := point.Value("id").(string)
		if !kept[pid] {
			continue
		}
		from, seen := []any{}, map[string]bool{pid: true}
		for _, v := range point.Value("from").([]any) {
			reach(v.(string), seen, &from)
		}
		copied := pyjson.NewObject()
		for _, key := range point.Keys() {
			copied.Set(key, point.Value(key))
		}
		keptPoints = append(keptPoints, copied.Set("from", from))
		usedLanes[point.Value("lane").(string)] = true
	}
	lanes := []any{}
	for _, l := range doc.Value("lanes").([]any) {
		if lane := l.(*pyjson.Object); usedLanes[lane.Value("id").(string)] {
			lanes = append(lanes, lane)
		}
	}
	return pyjson.NewObject("goal", doc.Value("goal"), "lanes", lanes, "points", keptPoints), nil
}

func annotateRoadmap(ctx context.Context, q sqlitedb.Querier, doc *pyjson.Object) error {
	points, _ := doc.Value("points").([]any)
	ids, sources := map[string]int64{}, map[string][]int64{}
	for _, p := range points {
		point := p.(*pyjson.Object)
		pid := point.Value("id").(string)
		units := []any{}
		for _, v := range point.Value("sources").([]any) {
			uid := v.(string)
			row, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT id, title, archived FROM units WHERE uid=?", uid)
			if err != nil {
				return err
			}
			found := ok && row.Int("archived") == 0
			title := ""
			if found {
				title = row.Str("title")
				ids[uid] = row.Int("id")
				sources[pid] = append(sources[pid], ids[uid])
			}
			units = append(units, pyjson.NewObject("uid", uid, "title", title, "found", found))
		}
		point.Set("units", units)
	}
	rows, err := sqlitedb.Query(ctx, q, "SELECT source_id, target_id FROM unit_links")
	if err != nil {
		return err
	}
	next := map[int64][]int64{}
	for _, r := range rows {
		a, b := r.Int("source_id"), r.Int("target_id")
		next[a], next[b] = append(next[a], b), append(next[b], a)
	}
	for _, p := range points {
		point := p.(*pyjson.Object)
		linked := []any{}
		for _, v := range point.Value("from").([]any) {
			if roadmapLinked(next, sources[point.Value("id").(string)], sources[v.(string)]) {
				linked = append(linked, v)
			}
		}
		point.Set("linked", linked)
	}
	return nil
}

// roadmapLinked: one of `from` reaches one of `to` in roadmapHops links, not
// passing through a unit that links to (almost) everything.
func roadmapLinked(next map[int64][]int64, from, to []int64) bool {
	goal, seen := map[int64]bool{}, map[int64]bool{}
	for _, id := range to {
		goal[id] = true
	}
	for _, id := range from {
		if goal[id] {
			return true
		}
		seen[id] = true
	}
	for hop, front := 0, from; hop < roadmapHops; hop++ {
		var reached []int64
		for _, id := range front {
			if hop > 0 && len(next[id]) >= roadmapHubLinks {
				continue
			}
			for _, n := range next[id] {
				if goal[n] {
					return true
				}
				if !seen[n] {
					seen[n] = true
					reached = append(reached, n)
				}
			}
		}
		front = reached
	}
	return false
}
