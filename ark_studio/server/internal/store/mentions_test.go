package store

import (
	"reflect"
	"testing"
)

func TestParseMentions(t *testing.T) {
	cases := map[string][]string{
		"@ana please check":                       {"ana"},
		"thanks @Bob.":                            {"Bob"},
		"cc @ana, @bob and @ANA again":            {"ana", "bob"},
		"mail ana@example.com":                    nil,
		"code `@ana` and\n```\n@bob\n```\n@carol": {"carol"},
		"(@dave) [@eve]":                          {"dave", "eve"},
		"@":                                       nil,
		"@first.last-2 ok":                        {"first.last-2"},
	}
	for body, want := range cases {
		if got := ParseMentions(body); !reflect.DeepEqual(got, want) {
			t.Errorf("ParseMentions(%q) = %v, want %v", body, got, want)
		}
	}
}

func TestReplyKeys(t *testing.T) {
	for key, want := range map[string]bool{"c:12": true, "m:12": true, "m:": false, "x:12": false, "m:1a": false} {
		if IsReplyKey(key) != want || ValidNeedsKey(key) != want {
			t.Errorf("%s: %v", key, !want)
		}
	}
}
