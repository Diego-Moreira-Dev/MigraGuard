package schema

import "strings"

// Issue is a problem found in a schema source, located at a position.
type Issue struct {
	Position
	Message string `json:"message"`
}

// String formats the issue as "file:line:column: message".
func (i Issue) String() string {
	if i.File == "" {
		return i.Message
	}
	return i.Position.String() + ": " + i.Message
}

// ValidationError reports every problem that makes a schema source unusable.
type ValidationError struct {
	Issues []Issue
}

func (e *ValidationError) Error() string {
	var b strings.Builder
	b.WriteString("invalid schema:")
	for _, issue := range e.Issues {
		b.WriteString("\n  - ")
		b.WriteString(issue.String())
	}
	return b.String()
}
