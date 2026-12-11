package report

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/Fong-fong/sonarqube-view/internal/core"
)

// oneLine keeps a message on one line so each issue stays one record for grep, cut and awk.
var oneLine = strings.NewReplacer("\t", " ", "\r\n", " ", "\n", " ", "\r", " ")

// TSV is one issue per line: severity, type, location, rule, message. No
// header, so `sona list | wc -l` counts issues.
func TSV(r core.Result) []byte {
	var b bytes.Buffer
	for _, is := range r.Issues {
		b.WriteString(strings.Join([]string{string(is.Severity), is.Type, Loc(r.Project, is), is.Rule, oneLine.Replace(is.Message)}, "\t"))
		b.WriteByte('\n')
	}
	return b.Bytes()
}

type listItem struct {
	Key      string        `json:"key"`
	Severity core.Severity `json:"severity"`
	Type     string        `json:"type"`
	Path     string        `json:"path"` // "" for project-level issues
	Line     int           `json:"line"`
	Rule     string        `json:"rule"`
	Message  string        `json:"message"`
	URL      string        `json:"url"`
}

// JSONLines is one JSON object per issue per line, for jq.
func JSONLines(host string, r core.Result) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b) // Encode appends the newline
	enc.SetEscapeHTML(false)
	for _, is := range r.Issues {
		err := enc.Encode(listItem{
			Key: is.Key, Severity: is.Severity, Type: is.Type,
			Path: core.FilePath(r.Project, is.Component), Line: is.Line,
			Rule: is.Rule, Message: is.Message, URL: core.IssueURL(host, r.Project, is.Key),
		})
		if err != nil {
			return nil, err
		}
	}
	return b.Bytes(), nil
}
