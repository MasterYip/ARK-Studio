// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package mediarefs

import (
	"reflect"
	"strconv"
	"testing"
)

func TestFind(t *testing.T) {
	cases := []struct {
		text string
		want []Ref
	}{
		{"no images here", nil},
		{"see ![shot.png](media:12) please", []Ref{{ID: 12, Name: "shot.png"}}},
		{"![a](/api/media/3/raw) and ![b](/api/agent/v1/media/4/raw?download=1)",
			[]Ref{{ID: 3, Name: "a"}, {ID: 4, Name: "b"}}},
		{"![p](/api/media/project/7/raw)", []Ref{{Project: true, ID: 7, Name: "p"}}},
		{"bare media:5 then GET /api/agent/v1/media/project/8/raw.", []Ref{{ID: 5}, {Project: true, ID: 8}}},
		{"twice ![x](media:5) media:5 /api/media/5/raw", []Ref{{ID: 5, Name: "x"}}},
		{"unit and project 5 differ: media:5 /api/media/project/5/raw", []Ref{{ID: 5}, {Project: true, ID: 5}}},
		{"media:0 xmedia:9 /files/api/media/9/raw notmedia:3", nil},
		{"https://ark.example/api/media/21/raw", []Ref{{ID: 21}}},
		{"first media:2 then ![later](media:1)", []Ref{{ID: 2}, {ID: 1, Name: "later"}}},
	}
	for _, c := range cases {
		if got := Find(c.text); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Find(%q) = %+v, want %+v", c.text, got, c.want)
		}
	}
}

func TestFindCap(t *testing.T) {
	text := ""
	for i := 1; i <= MaxRefs+5; i++ {
		text += " media:" + strconv.Itoa(i)
	}
	if n := len(Find(text)); n != MaxRefs {
		t.Fatalf("got %d refs, want %d", n, MaxRefs)
	}
}

func TestURLs(t *testing.T) {
	r := Ref{ID: 4}
	if r.AgentURL() != "/api/agent/v1/media/4/raw" || r.WebURL() != "/api/media/4/raw" {
		t.Fatal(r.AgentURL(), r.WebURL())
	}
	p := Ref{Project: true, ID: 4}
	if p.AgentURL() != "/api/agent/v1/media/project/4/raw" || p.WebURL() != "/api/media/project/4/raw" {
		t.Fatal(p.AgentURL(), p.WebURL())
	}
	if _, ok := Parse("media:x"); ok {
		t.Fatal("media:x parsed")
	}
}
