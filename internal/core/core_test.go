package core

import (
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLocation(t *testing.T) {
	cases := []struct {
		is   Issue
		want string
	}{
		{Issue{Component: "proj:a/b.go", Line: 9}, "a/b.go:9"},
		{Issue{Component: "proj:a/b.go"}, "a/b.go"},
		{Issue{Component: "proj"}, ""},
		{Issue{Component: "other:a.go", Line: 1}, ""},
	}
	for _, c := range cases {
		if got := c.is.Location("proj"); got != c.want {
			t.Errorf("%+v: got %q want %q", c.is, got, c.want)
		}
	}
}

func keys(is []Issue) string {
	var s []string
	for _, i := range is {
		s = append(s, i.Key)
	}
	return strings.Join(s, ",")
}

func TestSortBySeverity(t *testing.T) {
	in := []Issue{
		{Key: "m1", Severity: "MINOR"}, {Key: "b1", Severity: "BLOCKER"}, {Key: "i1", Severity: "INFO"},
		{Key: "m2", Severity: "MINOR"}, {Key: "c1", Severity: "CRITICAL"}, {Key: "j1", Severity: "MAJOR"},
	}
	got := SortBySeverity(in)
	if keys(got) != "b1,c1,j1,m1,m2,i1" {
		t.Errorf("got %s; want BLOCKER..INFO, stable within a severity", keys(got))
	}
	if keys(in) != "m1,b1,i1,m2,c1,j1" {
		t.Errorf("input was mutated: %s", keys(in))
	}
}

func TestFilterBySeverity(t *testing.T) {
	in := []Issue{{Key: "b1", Severity: "BLOCKER"}, {Key: "m1", Severity: "MINOR"}, {Key: "b2", Severity: "BLOCKER"}}
	cases := map[Severity]string{Blocker: "b1,b2", Minor: "m1", Info: ""}
	for sev, want := range cases {
		if got := keys(FilterBySeverity(in, sev)); got != want {
			t.Errorf("%s: got %q want %q", sev, got, want)
		}
	}
}

func TestMorePages(t *testing.T) {
	cases := []struct {
		name                     string
		fetched, lastPage, total int
		want                     bool
	}{
		{"first of two pages", 500, 500, 700, true},
		{"got everything", 700, 200, 700, false},
		{"server returned an empty page", 500, 0, 700, false},
		{"stop at SonarQube's 10,000 cap", 10000, 500, 25000, false},
	}
	for _, c := range cases {
		if got := MorePages(c.fetched, c.lastPage, c.total); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

func TestTaskOutcome(t *testing.T) {
	cases := []struct {
		status        string
		done, wantErr bool
	}{
		{"SUCCESS", true, false},
		{"FAILED", true, true},
		{"CANCELED", true, true},
		{"PENDING", false, false},
		{"IN_PROGRESS", false, false},
	}
	for _, c := range cases {
		done, err := TaskOutcome("T1", c.status, "boom")
		if done != c.done || (err != nil) != c.wantErr {
			t.Errorf("%s: done=%v err=%v", c.status, done, err)
		}
		if err != nil && !strings.Contains(err.Error(), "T1") {
			t.Errorf("%s: error should name the task: %v", c.status, err)
		}
	}
}

func TestParseTaskFile(t *testing.T) {
	got := ParseTaskFile("projectKey=proj\r\nserverUrl=http://sq\nceTaskUrl=http://sq/api/ce/task?id=T1\nceTaskId=T1\n\njunk\n")
	if got != (Task{ProjectKey: "proj", CETaskID: "T1"}) {
		t.Errorf("got %+v", got)
	}
}

func TestResolveTask(t *testing.T) {
	task := Task{ProjectKey: "fromfile", CETaskID: "T1"}
	cases := []struct {
		name, explicit       string
		task                 Task
		project, id, errText string
	}{
		{"env wins over the task file", "fromenv", task, "fromenv", "T1", ""},
		{"falls back to the task file", "", task, "fromfile", "T1", ""},
		{"no task file: no wait", "fromenv", Task{}, "fromenv", "", ""},
		{"no project anywhere", "", Task{}, "", "", "SONAR_PROJECT_KEY"},
	}
	for _, c := range cases {
		p, id, err := ResolveTask(c.explicit, c.task, ".scannerwork/report-task.txt")
		if p != c.project || id != c.id {
			t.Errorf("%s: got %q %q", c.name, p, id)
		}
		if (c.errText == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.errText)) {
			t.Errorf("%s: err %v", c.name, err)
		}
	}
}

func TestNextSnapshot(t *testing.T) {
	t1, t2 := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC), time.Date(2026, 11, 27, 10, 5, 0, 0, time.UTC)
	good := Result{Project: "proj", Gate: Gate{Status: "OK"}}
	boom := errors.New("sonarqube down")

	s := NextSnapshot(Snapshot{}, good, nil, t1)
	if s.Result.Gate.Status != "OK" || !s.At.Equal(t1) || s.Err != nil {
		t.Fatalf("first load: %+v", s)
	}

	s = NextSnapshot(s, Result{}, boom, t2)
	if s.Result.Project != "proj" || !s.At.Equal(t1) || s.Err != boom {
		t.Fatalf("failed refresh must keep the last good data and its time: %+v", s)
	}

	s = NextSnapshot(s, Result{Project: "proj", Gate: Gate{Status: "ERROR"}}, nil, t2)
	if s.Result.Gate.Status != "ERROR" || !s.At.Equal(t2) || s.Err != nil {
		t.Fatalf("successful refresh must replace data and clear the error: %+v", s)
	}
}

func TestIssueURL(t *testing.T) {
	cases := []struct{ project, key, want string }{
		{"proj", "AYx1", "http://sq/project/issues?id=proj&open=AYx1"},
		// Maven-style keys contain ":"; "&" or a space would otherwise break the query
		{"com.acme:app", "AYx1", "http://sq/project/issues?id=com.acme%3Aapp&open=AYx1"},
		{"a&b c", "K&1", "http://sq/project/issues?id=a%26b+c&open=K%261"},
	}
	for _, c := range cases {
		if got := IssueURL("http://sq", c.project, c.key); got != c.want {
			t.Errorf("%q %q: got %s", c.project, c.key, got)
		}
	}
}

func TestSeveritiesOrder(t *testing.T) {
	want := []Severity{"BLOCKER", "CRITICAL", "MAJOR", "MINOR", "INFO"}
	if !slices.Equal(Severities, want) {
		t.Errorf("got %v", Severities)
	}
}

func TestGateFailed(t *testing.T) {
	for status, want := range map[GateStatus]bool{"ERROR": true, "OK": false, "NONE": false, "": false} {
		if got := status.Failed(); got != want {
			t.Errorf("%q: got %v", status, got)
		}
	}
}

func TestSnapshotLoaded(t *testing.T) {
	at := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	if (Snapshot{}).Loaded() {
		t.Error("zero snapshot is not loaded")
	}
	if NextSnapshot(Snapshot{}, Result{}, errors.New("down"), at).Loaded() {
		t.Error("a first load that failed is not loaded")
	}
	if !NextSnapshot(Snapshot{}, Result{Project: "p"}, nil, at).Loaded() {
		t.Error("a successful load is loaded")
	}
}

func TestParseFilter(t *testing.T) {
	cases := []struct {
		query string
		want  Filter
	}{
		{"", Filter{}},
		{"severity=BLOCKER&q=+password+", Filter{Severity: Blocker, Query: "password"}},
		{"severity=blocker", Filter{}}, // exact names only; anything else means no filter
		{"severity=ALL", Filter{}},
		{"severity=<script>", Filter{}},
	}
	for _, c := range cases {
		v, _ := url.ParseQuery(c.query)
		if got := ParseFilter(v); got != c.want {
			t.Errorf("%q: got %+v want %+v", c.query, got, c.want)
		}
	}
}

func TestFilterApply(t *testing.T) {
	in := []Issue{
		{Key: "a", Severity: Blocker, Rule: "go:S2068", Component: "p:config/db.go", Line: 7, Message: "Hard-coded password"},
		{Key: "b", Severity: Minor, Rule: "go:S117", Component: "p:internal/api.go", Line: 3, Message: "Rename variable"},
		{Key: "c", Severity: Blocker, Rule: "go:S1", Component: "p:main.go", Message: "Something else"},
	}
	cases := []struct {
		f    Filter
		want string
	}{
		{Filter{}, "a,b,c"},
		{Filter{Severity: Blocker}, "a,c"},
		{Filter{Query: "PASSWORD"}, "a"},  // message, case-insensitive
		{Filter{Query: "s117"}, "b"},      // rule
		{Filter{Query: "internal/"}, "b"}, // file path
		{Filter{Severity: Minor, Query: "password"}, ""},
	}
	for _, c := range cases {
		if got := keys(c.f.Apply("p", in)); got != c.want {
			t.Errorf("%+v: got %q want %q", c.f, got, c.want)
		}
	}
}

func TestDashboardURL(t *testing.T) {
	if got := DashboardURL("http://sq", "com.acme:app"); got != "http://sq/dashboard?id=com.acme%3Aapp" {
		t.Errorf("got %s", got)
	}
}

func TestPollTag(t *testing.T) {
	at := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	base := Snapshot{Result: Result{Project: "p"}, At: at}
	f := Filter{Severity: Major}
	tag := PollTag("run1", base, f)
	if tag == "" || tag != PollTag("run1", base, f) {
		t.Fatalf("tag must be stable and non-empty: %q", tag)
	}
	failed := NextSnapshot(base, Result{}, errors.New("down"), at) // keeps the data, new generation
	for name, other := range map[string]string{
		"reloaded":       PollTag("run1", Snapshot{Result: base.Result, At: at, Gen: 1}, f), // same clock tick, still new
		"refresh failed": PollTag("run1", failed, f),
		"other filter":   PollTag("run1", base, Filter{Severity: Minor}),
		"other search":   PollTag("run1", base, Filter{Severity: Major, Query: "x"}),
		"sona restarted": PollTag("run2", base, f), // Gen starts over; an open page must not get a stale 304
	} {
		if other == tag {
			t.Errorf("%s: tag did not change", name)
		}
	}
	if strings.ContainsAny(tag, " \t\r\n\"") {
		t.Errorf("tag must be safe in a header and an attribute: %q", tag)
	}
}

// Every refresh, failed or not, gets a new generation, so two refreshes in
// the same clock tick (coarse on Windows) still look different to pollers.
func TestNextSnapshotGeneration(t *testing.T) {
	at := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	s1 := NextSnapshot(Snapshot{}, Result{Project: "p"}, nil, at)
	s2 := NextSnapshot(s1, Result{Project: "p"}, nil, at)
	s3 := NextSnapshot(s2, Result{}, errors.New("down"), at)
	if s1.Gen != 1 || s2.Gen != 2 || s3.Gen != 3 {
		t.Fatalf("gens %d %d %d, want 1 2 3", s1.Gen, s2.Gen, s3.Gen)
	}
	if PollTag("run1", s1, Filter{}) == PollTag("run1", s2, Filter{}) {
		t.Error("same-tick refreshes must give different poll tags")
	}
}

func TestSelectProjects(t *testing.T) {
	got := SelectProjects([]Project{
		{Key: "b", Name: "Same"}, {Key: "a", Name: "Same"}, {Key: "z"}, {Key: ""}, {Key: "b", Name: "Dup"}, {Key: "skip", Name: "Skip"},
	}, regexp.MustCompile(`^(a|b|z)$`))
	want := []Project{{Key: "a", Name: "Same"}, {Key: "b", Name: "Same"}, {Key: "z", Name: "z"}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestFailingConditions(t *testing.T) {
	got := FailingConditions(Gate{Conditions: []Condition{
		{Status: "ERROR", MetricKey: "new_coverage", Comparator: "LT", ActualValue: "40", ErrorThreshold: "80"},
		{Status: "OK", MetricKey: "new_bugs", Comparator: "GT", ActualValue: "0", ErrorThreshold: "0"},
		{Status: "ERROR", MetricKey: "new_violations", Comparator: "GT", ActualValue: "3", ErrorThreshold: "0"},
		{Status: "ERROR", MetricKey: "odd"},
	}})
	want := []string{"new_coverage 40 < 80", "new_violations 3 > 0", "odd"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}
