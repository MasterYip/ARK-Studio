// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Package mediarefs finds the images a comment or message refers to
// (D-0062): people paste images into ARK's text boxes, which upload them and
// insert a Markdown reference.  The agent update feed and message objects
// list them as attachments with the URL an agent downloads them from.
//
// Recognised references (with or without Markdown around them):
//
//	media:12                         an attachment of a unit (unit_media id)
//	/api/media/12/raw                the same, as the browser links it
//	/api/agent/v1/media/12/raw       the same, as an agent links it
//	/api/media/project/7/raw         an image of the project, not of a unit
//	/api/agent/v1/media/project/7/raw
package mediarefs

import (
	"regexp"
	"strconv"
	"strings"
)

// MaxRefs caps the references read from one text.
const MaxRefs = 20

// Ref is one referenced image.  Project is true for project media (no unit).
type Ref struct {
	Project bool
	ID      int64
	Name    string // the Markdown alt text or link label, "" when none
}

// AgentURL is where an agent downloads the file (with its token).
func (r Ref) AgentURL() string {
	if r.Project {
		return "/api/agent/v1/media/project/" + strconv.FormatInt(r.ID, 10) + "/raw"
	}
	return "/api/agent/v1/media/" + strconv.FormatInt(r.ID, 10) + "/raw"
}

// WebURL is the browser's link to the file.
func (r Ref) WebURL() string {
	if r.Project {
		return "/api/media/project/" + strconv.FormatInt(r.ID, 10) + "/raw"
	}
	return "/api/media/" + strconv.FormatInt(r.ID, 10) + "/raw"
}

var (
	// ![alt](target) or [label](target); target up to the closing parenthesis.
	mdLink = regexp.MustCompile(`!?\[([^\]\n]{0,300})\]\(\s*<?([^)\s>]+)>?(?:\s+"[^"\n]*")?\s*\)`)
	// A bare reference anywhere (not part of a longer word or path).
	bare = regexp.MustCompile(`(?:^|[^A-Za-z0-9_/:-])(media:\d+|(?:https?://[^\s/()]+)?/api/(?:agent/v1/)?media/(?:project/)?\d+/raw)`)
	// The target forms.
	target = regexp.MustCompile(`\A(?:media:(\d+)|(?:https?://[^\s/()]+)?/api/(?:agent/v1/)?media/(project/)?(\d+)/raw(?:[?#][^\s)]*)?)\z`)
)

// Parse reads one link target; ok is false when it is not a media reference.
func Parse(raw string) (Ref, bool) {
	m := target.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return Ref{}, false
	}
	digits, project := m[1], false
	if digits == "" {
		digits, project = m[3], m[2] != ""
	}
	id, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || id <= 0 {
		return Ref{}, false
	}
	return Ref{Project: project, ID: id}, true
}

// Find returns the media references of text in order of appearance, each
// once (at most MaxRefs).  A Markdown link gives the reference its name.
func Find(text string) []Ref {
	if !strings.Contains(text, "media") {
		return nil
	}
	type key struct {
		project bool
		id      int64
	}
	var out []Ref
	seen := map[key]int{}
	add := func(r Ref) {
		k := key{r.Project, r.ID}
		if i, ok := seen[k]; ok {
			if out[i].Name == "" {
				out[i].Name = r.Name
			}
			return
		}
		if len(out) >= MaxRefs {
			return
		}
		seen[k] = len(out)
		out = append(out, r)
	}
	// Markdown links first (they carry names), masking them for the bare pass.
	masked := []byte(text)
	for _, loc := range mdLink.FindAllStringSubmatchIndex(text, -1) {
		if r, ok := Parse(text[loc[4]:loc[5]]); ok {
			r.Name = strings.TrimSpace(text[loc[2]:loc[3]])
			add(r)
			for i := loc[0]; i < loc[1]; i++ {
				masked[i] = ' '
			}
		}
	}
	for _, m := range bare.FindAllStringSubmatch(string(masked), -1) {
		if r, ok := Parse(m[1]); ok {
			add(r)
		}
	}
	// Keep the order of appearance: Markdown and bare references interleave.
	if len(out) > 1 {
		pos := func(r Ref) int {
			forms := []string{r.WebURL(), r.AgentURL()}
			if !r.Project {
				forms = append(forms, "media:"+strconv.FormatInt(r.ID, 10))
			}
			best := -1
			for _, f := range forms {
				if i := strings.Index(text, f); i >= 0 && (best < 0 || i < best) {
					best = i
				}
			}
			return best
		}
		sortStable(out, pos)
	}
	return out
}

func sortStable(refs []Ref, pos func(Ref) int) {
	p := make([]int, len(refs))
	for i, r := range refs {
		p[i] = pos(r)
	}
	for i := 1; i < len(refs); i++ {
		for j := i; j > 0 && p[j] < p[j-1]; j-- {
			refs[j], refs[j-1] = refs[j-1], refs[j]
			p[j], p[j-1] = p[j-1], p[j]
		}
	}
}
