package core

import (
	"slices"
	"strconv"
	"strings"
)

// Version is a SonarQube server's major.minor. The zero Version means the
// server would not say; sona then assumes a current server.
type Version struct{ Major, Minor int }

// ParseVersion reads /api/server/version: "9.9.4.87374", "10.4.1.88267",
// "2025.1.0.102418" (Server) or "25.1.0.102122" (Community Build).
func ParseVersion(s string) Version {
	parts := strings.Split(strings.TrimSpace(s), ".")
	if len(parts) < 2 {
		return Version{}
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || major <= 0 || minor < 0 {
		return Version{}
	}
	return Version{major, minor}
}

func (v Version) known() bool { return v != Version{} }

// AtLeast reports whether v is major.minor or newer. An unknown version is
// treated as current, so it is newer than everything.
func (v Version) AtLeast(major, minor int) bool {
	return !v.known() || v.Major > major || (v.Major == major && v.Minor >= minor)
}

// OpenIssueFilter is the /api/issues/search parameter that keeps only open
// issues. issueStatuses exists from 10.4; older servers ignore it and would
// return resolved and closed issues too, so they get resolved=false. The two
// are never sent together: resolved is deprecated on new servers, and some
// return nothing for the deprecated filters (seen on Community Build 26.4).
func OpenIssueFilter(v Version) (param, value string) {
	if v.AtLeast(10, 4) {
		return "issueStatuses", "OPEN,CONFIRMED"
	}
	return "resolved", "false"
}

// SummaryFacets is the facets parameter for a dashboard card. The impact
// facets exist from 10.2 and an older server rejects an unknown facet, so
// they are only asked for when the server is known to have them.
func SummaryFacets(v Version) string {
	if v.known() && v.AtLeast(10, 2) {
		return "severities,types,impactSeverities,impactSoftwareQualities"
	}
	return "severities,types"
}

// Impact is one entry of an issue's impacts in SonarQube's newer model
// (10.2+), which deprecates the single severity and type.
type Impact struct {
	SoftwareQuality string `json:"softwareQuality"` // SECURITY, RELIABILITY, MAINTAINABILITY
	Severity        string `json:"severity"`        // BLOCKER, HIGH, MEDIUM, LOW, INFO
}

// impactSeverity and impactType are SonarQube's own mapping between the two
// models.
var impactSeverity = map[string]Severity{"BLOCKER": Blocker, "HIGH": Critical, "MEDIUM": Major, "LOW": Minor, "INFO": Info}

var impactType = map[string]string{"RELIABILITY": "BUG", "SECURITY": "VULNERABILITY", "MAINTAINABILITY": "CODE_SMELL"}

// FromImpacts gives the legacy severity and type of an issue's worst impact;
// "" when there is no impact sona knows.
func FromImpacts(impacts []Impact) (Severity, string) {
	best, sev, typ := len(Severities), Severity(""), ""
	for _, im := range impacts {
		s, ok := impactSeverity[im.Severity]
		if i := slices.Index(Severities, s); ok && i < best {
			best, sev, typ = i, s, impactType[im.SoftwareQuality]
		}
	}
	return sev, typ
}

// FillFromImpacts sets the severity and type of issues that come without
// them, as servers that drop the deprecated fields will send them. Issues
// that still have them keep them: they are what the server shows.
func FillFromImpacts(issues []Issue) {
	for i := range issues {
		is := &issues[i]
		if is.Severity != "" && is.Type != "" {
			continue
		}
		sev, typ := FromImpacts(is.Impacts)
		if is.Severity == "" {
			is.Severity = sev
		}
		if is.Type == "" {
			is.Type = typ
		}
	}
}

// AddImpactCounts fills a summary's severity and type counts from the impact
// facets when the server sent no legacy ones. An issue with impacts on
// several qualities counts once for each, as SonarQube counts it.
func AddImpactCounts(s *Summary, impactSeverities, impactQualities map[string]int) {
	if len(s.Severities) == 0 {
		for k, n := range impactSeverities {
			if sev, ok := impactSeverity[k]; ok {
				s.Severities[sev] += n
			}
		}
	}
	if len(s.Types) == 0 {
		for k, n := range impactQualities {
			if typ, ok := impactType[k]; ok {
				s.Types[typ] += n
			}
		}
	}
}
