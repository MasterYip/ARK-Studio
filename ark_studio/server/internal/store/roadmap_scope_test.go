// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func scopedDoc(points ...*pyjson.Object) *pyjson.Object {
	list := make([]any, len(points))
	for i, p := range points {
		list[i] = p
	}
	return pyjson.NewObject("goal", "Goal", "lanes", []any{
		pyjson.NewObject("id", "L1", "name", "One", "question", "Q1"),
		pyjson.NewObject("id", "L2", "name", "Two", "question", "Q2"),
	}, "points", list)
}

func scopedPoint(id, lane, date, source string, from ...string) *pyjson.Object {
	f := make([]any, len(from))
	for i, s := range from {
		f[i] = s
	}
	return pyjson.NewObject("id", id, "lane", lane, "date", date, "kind", "ok", "label", "Step "+id,
		"sources", []any{source}, "from", f)
}

func roadmapPointIDs(t *testing.T, out *pyjson.Object) ([]string, map[string][]any, []string) {
	t.Helper()
	doc, _ := out.Value("roadmap").(*pyjson.Object)
	if doc == nil {
		return nil, nil, nil
	}
	var ids, lanes []string
	from := map[string][]any{}
	for _, p := range doc.Value("points").([]any) {
		point := p.(*pyjson.Object)
		id := point.Value("id").(string)
		ids = append(ids, id)
		from[id] = point.Value("from").([]any)
	}
	for _, l := range doc.Value("lanes").([]any) {
		lanes = append(lanes, l.(*pyjson.Object).Value("id").(string))
	}
	return ids, from, lanes
}

// A topic or line without its own roadmap shows the part of the project's
// that comes from its units; one that saves its own keeps its revisions
// apart from the project's.
func TestScopedRoadmap(t *testing.T) {
	ctx := context.Background()
	st := reviewStore(t)
	e1 := mkUnit(t, st, pyjson.NewObject("type", "experiment", "title", "E1", "tags", []any{"branch:alpha"}), "user")
	e2 := mkUnit(t, st, pyjson.NewObject("type", "decision", "title", "E2", "tags", []any{"branch:alpha/sub"}), "user")
	e3 := mkUnit(t, st, pyjson.NewObject("type", "experiment", "title", "E3", "tags", []any{"branch:beta"}), "user")
	e4 := mkUnit(t, st, pyjson.NewObject("type", "claim", "title", "E4", "tags", []any{"focus"}), "user")
	topic := mkUnit(t, st, pyjson.NewObject("type", "topic", "title", "Focus", "members", []any{e4}), "user")

	project, err := st.SaveRoadmap(ctx, scopedDoc(
		scopedPoint("p1", "L1", "2026-12-01", e1),
		scopedPoint("p2", "L1", "2026-12-02", e3, "p1"),
		scopedPoint("p3", "L1", "2026-12-03", e2, "p2"),
		scopedPoint("p4", "L2", "2026-12-03", e4)), 0, "user")
	if err != nil {
		t.Fatal(err)
	}

	// The line (with the lines below it): p1 and p3, p3 now coming from p1.
	line, err := st.ScopedRoadmap(ctx, "line:alpha")
	if err != nil {
		t.Fatal(err)
	}
	ids, from, lanes := roadmapPointIDs(t, line)
	if line.Value("scope") != "line:branch:alpha" || line.Value("own") != false || line.Value("revision") != int64(0) ||
		line.Value("project_revision") != project.Revision {
		t.Fatalf("derived line reply: %v", line)
	}
	if !reflect.DeepEqual(ids, []string{"p1", "p3"}) || !reflect.DeepEqual(from["p3"], []any{"p1"}) || !reflect.DeepEqual(lanes, []string{"L1"}) {
		t.Fatalf("derived line: points %v from %v lanes %v", ids, from, lanes)
	}
	if limits := line.Value("limits").(*pyjson.Object); limits.Value("evidence") != int64(2) {
		t.Fatalf("line evidence: %v", limits)
	}
	if same, _ := st.ScopedRoadmap(ctx, "line:branch:alpha"); same.Value("scope") != "line:branch:alpha" {
		t.Fatalf("a line by its tag: %v", same.Value("scope"))
	}
	// The topic: its member's point and lane only.
	byTopic, err := st.ScopedRoadmap(ctx, "topic:"+topic)
	if err != nil {
		t.Fatal(err)
	}
	if ids, _, lanes := roadmapPointIDs(t, byTopic); byTopic.Value("scope") != "topic:"+topic ||
		!reflect.DeepEqual(ids, []string{"p4"}) || !reflect.DeepEqual(lanes, []string{"L2"}) {
		t.Fatalf("derived topic: %v %v %v", byTopic.Value("scope"), ids, lanes)
	}
	// A line with no point in the project's roadmap has none.
	mkUnit(t, st, pyjson.NewObject("type", "task", "title", "G", "tags", []any{"branch:gamma"}), "user")
	if empty, err := st.ScopedRoadmap(ctx, "line:gamma"); err != nil || empty.Value("roadmap") != nil || empty.Value("own") != false {
		t.Fatalf("line without points: %v %v", err, empty)
	}

	// The line saves its own; a source from another line is kept with a warning.
	saved, err := st.SaveScopedRoadmap(ctx, "line:alpha", scopedDoc(
		scopedPoint("a1", "L1", "2026-12-01", e1),
		scopedPoint("a2", "L1", "2026-12-04", e3, "a1")), 0, "user")
	if err != nil {
		t.Fatal(err)
	}
	if saved.Scope != "line:branch:alpha" || len(saved.Warnings) != 1 || !strings.Contains(saved.Warnings[0], "outside this line") {
		t.Fatalf("own line save: %+v", saved)
	}
	line, _ = st.ScopedRoadmap(ctx, "line:alpha")
	if ids, _, _ := roadmapPointIDs(t, line); line.Value("own") != true || line.Value("revision") != saved.Revision ||
		!reflect.DeepEqual(ids, []string{"a1", "a2"}) || line.Value("project_revision") != nil {
		t.Fatalf("own line read: %v", line)
	}
	if _, err := st.SaveScopedRoadmap(ctx, "line:alpha", scopedDoc(scopedPoint("a1", "L1", "2026-12-01", e1)), 0, "user"); !errors.Is(err, ErrRoadmapStale) {
		t.Fatalf("stale line save: %v", err)
	}
	// The project's revision is its own: the line's save did not move it.
	whole, _ := st.Roadmap(ctx)
	scoped := whole.Value("scoped").([]any)
	if whole.Value("revision") != project.Revision || len(scoped) != 1 ||
		scoped[0].(*pyjson.Object).Value("scope") != "line:branch:alpha" {
		t.Fatalf("project read: revision %v scoped %v", whole.Value("revision"), scoped)
	}
	if _, err := st.SaveRoadmap(ctx, scopedDoc(scopedPoint("p1", "L1", "2026-12-01", e1)), project.Revision, "user"); err != nil {
		t.Fatalf("project save after a line save: %v", err)
	}
	if checked, err := st.CheckScopedRoadmap(ctx, "topic:"+topic, scopedDoc(scopedPoint("t1", "L2", "2026-12-03", e4)), 0); err != nil || len(checked.Warnings) != 0 {
		t.Fatalf("topic check: %+v %v", checked, err)
	}

	for _, bad := range []string{"foo:bar", "line:bad tag", "topic:" + e1} {
		if _, err := st.ScopedRoadmap(ctx, bad); err == nil {
			t.Errorf("scope %q was accepted", bad)
		}
	}
}

// A table made before roadmaps had scopes holds the project's roadmap; the
// next save adds the column.
func TestRoadmapTableWithoutScope(t *testing.T) {
	ctx := context.Background()
	st := reviewStore(t)
	e1 := mkUnit(t, st, pyjson.NewObject("type", "experiment", "title", "E1", "tags", []any{"branch:alpha"}), "user")
	doc, err := cleanRoadmap(scopedDoc(scopedPoint("p1", "L1", "2026-12-01", e1)))
	if err != nil {
		t.Fatal(err)
	}
	err = st.write(ctx, func(w *wtx) error {
		w.units = []int64{}
		if _, err := w.q.ExecContext(ctx, `CREATE TABLE project_roadmap(revision INTEGER PRIMARY KEY AUTOINCREMENT,
			doc TEXT NOT NULL, created_by TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL)`); err != nil {
			return err
		}
		_, err := w.q.ExecContext(ctx, "INSERT INTO project_roadmap(doc,created_at) VALUES(?,?)", string(pyjson.Dumps(doc)), "2026-12-01T00:00:00Z")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if whole, err := st.Roadmap(ctx); err != nil || whole.Value("revision") != int64(1) || whole.Value("roadmap") == nil {
		t.Fatalf("old table, project: %v %v", err, whole)
	}
	if line, err := st.ScopedRoadmap(ctx, "line:alpha"); err != nil || line.Value("own") != false || line.Value("project_revision") != int64(1) {
		t.Fatalf("old table, line: %v %v", err, line)
	}
	saved, err := st.SaveScopedRoadmap(ctx, "line:alpha", scopedDoc(scopedPoint("a1", "L1", "2026-12-02", e1)), 0, "user")
	if err != nil {
		t.Fatal(err)
	}
	if whole, _ := st.Roadmap(ctx); whole.Value("revision") != int64(1) {
		t.Fatalf("the old rows stay the project's: %v", whole.Value("revision"))
	}
	if line, _ := st.ScopedRoadmap(ctx, "line:alpha"); line.Value("revision") != saved.Revision || line.Value("own") != true {
		t.Fatalf("line after the column was added: %v", line)
	}
}
