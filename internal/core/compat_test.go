package core

import (
	"maps"
	"testing"
)

func TestParseVersion(t *testing.T) {
	cases := map[string]Version{
		"9.9.4.87374":        {9, 9},
		"10.4.1.88267\n":     {10, 4},
		"2025.1.0.102418":    {2025, 1},
		"25.1.0.102122":      {25, 1},
		"":                   {},
		"<html>login</html>": {},
		"10":                 {},
	}
	for in, want := range cases {
		if got := ParseVersion(in); got != want {
			t.Errorf("ParseVersion(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestOpenIssueFilter(t *testing.T) {
	cases := []struct {
		v          Version
		param, val string
		facets     string
	}{
		{Version{9, 9}, "resolved", "false", "severities,types"},
		{Version{10, 3}, "resolved", "false", "severities,types,impactSeverities,impactSoftwareQualities"},
		{Version{10, 4}, "issueStatuses", "OPEN,CONFIRMED", "severities,types,impactSeverities,impactSoftwareQualities"},
		{Version{2025, 1}, "issueStatuses", "OPEN,CONFIRMED", "severities,types,impactSeverities,impactSoftwareQualities"},
		{Version{}, "issueStatuses", "OPEN,CONFIRMED", "severities,types"}, // unknown: current filter, facets every server has
	}
	for _, c := range cases {
		p, v := OpenIssueFilter(c.v)
		if p != c.param || v != c.val {
			t.Errorf("OpenIssueFilter(%v) = %s=%s, want %s=%s", c.v, p, v, c.param, c.val)
		}
		if f := SummaryFacets(c.v); f != c.facets {
			t.Errorf("SummaryFacets(%v) = %s, want %s", c.v, f, c.facets)
		}
	}
}

func TestFillFromImpacts(t *testing.T) {
	issues := []Issue{
		{Key: "new", Impacts: []Impact{{"MAINTAINABILITY", "LOW"}, {"SECURITY", "HIGH"}}},
		{Key: "legacy", Severity: Minor, Type: "CODE_SMELL", Impacts: []Impact{{"SECURITY", "BLOCKER"}}},
		{Key: "unknown", Impacts: []Impact{{"FUTURE", "WEIRD"}}},
	}
	FillFromImpacts(issues)
	if is := issues[0]; is.Severity != Critical || is.Type != "VULNERABILITY" {
		t.Errorf("worst impact not used: %+v", is)
	}
	if is := issues[1]; is.Severity != Minor || is.Type != "CODE_SMELL" {
		t.Errorf("legacy fields overwritten: %+v", is)
	}
	if is := issues[2]; is.Severity != "" || is.Type != "" {
		t.Errorf("unknown impact mapped: %+v", is)
	}
}

func TestAddImpactCounts(t *testing.T) {
	s := Summary{Severities: map[Severity]int{}, Types: map[string]int{}}
	AddImpactCounts(&s, map[string]int{"HIGH": 2, "BLOCKER": 1, "LOW": 4}, map[string]int{"RELIABILITY": 3, "MAINTAINABILITY": 4})
	if !maps.Equal(s.Severities, map[Severity]int{Critical: 2, Blocker: 1, Minor: 4}) || !maps.Equal(s.Types, map[string]int{"BUG": 3, "CODE_SMELL": 4}) {
		t.Fatalf("impact counts = %+v", s)
	}
	legacy := Summary{Severities: map[Severity]int{Major: 5}, Types: map[string]int{"BUG": 5}}
	AddImpactCounts(&legacy, map[string]int{"HIGH": 9}, map[string]int{"SECURITY": 9})
	if legacy.Severities[Critical] != 0 || legacy.Types["VULNERABILITY"] != 0 {
		t.Fatalf("legacy counts mixed with impact counts: %+v", legacy)
	}
}
