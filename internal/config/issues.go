package config

import (
	"fmt"
	"sort"
	"strings"
)

type Issue struct {
	Path    string
	Message string
}

func (i Issue) String() string {
	if i.Path == "" {
		return i.Message
	}
	return i.Path + ": " + i.Message
}

type ValidationError struct {
	Issues []Issue
}

func (e *ValidationError) Error() string {
	lines := make([]string, 0, len(e.Issues))
	for _, issue := range e.Issues {
		lines = append(lines, issue.String())
	}
	return fmt.Sprintf("invalid config (%d problem(s)):\n  %s", len(e.Issues), strings.Join(lines, "\n  "))
}

type issueList struct {
	issues []Issue
}

func (l *issueList) add(path, format string, args ...any) {
	l.issues = append(l.issues, Issue{Path: path, Message: fmt.Sprintf(format, args...)})
}

func (l *issueList) err() error {
	if len(l.issues) == 0 {
		return nil
	}
	sorted := append([]Issue(nil), l.issues...)
	sort.SliceStable(sorted, func(a, b int) bool { return sorted[a].Path < sorted[b].Path })
	return &ValidationError{Issues: sorted}
}
