// Copied from github.com/gomcpgo/undocx at commit 5d50a87 and adapted. A fix
// made here is likely needed there too.

// Package diag holds what every layer reports problems with: the errors a
// caller can act on, and the list of warnings for what was dropped or
// approximated.
package diag

import (
	"errors"
	"fmt"
)

// ErrDamaged means the file is too damaged to read.
var ErrDamaged = errors.New("docxtohtml: the document is damaged")

// Damaged returns an error that matches ErrDamaged and says what is wrong.
func Damaged(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrDamaged, fmt.Sprintf(format, args...))
}

// LimitError means the document exceeded a limit. What names the thing that
// was limited and Limit is the bound it ran into.
type LimitError struct {
	What  string
	Limit int64
}

func (e *LimitError) Error() string {
	return fmt.Sprintf("docxtohtml: %s exceeds the limit of %d", e.What, e.Limit)
}

// Warning describes something that was dropped or approximated.
type Warning struct {
	// Kind identifies the kind of problem and is stable across releases.
	Kind string
	// Message describes it for a person.
	Message string
	// Count is how many times it happened.
	Count int
}

// WarnLimit is the kind of the warning that says other warnings were dropped.
const WarnLimit = "limit"

// Log collects warnings, up to a maximum. The same warning is kept once, with
// a count.
type Log struct {
	max     int
	list    []Warning
	index   map[[2]string]int
	dropped int
}

// NewLog returns a log that keeps at most max warnings.
func NewLog(max int) *Log {
	return &Log{max: max, index: map[[2]string]int{}}
}

// Add records a warning.
func (l *Log) Add(kind, format string, args ...any) {
	l.Count(kind, fmt.Sprintf(format, args...), 1)
}

// Count records something that happened n times.
func (l *Log) Count(kind, message string, n int) {
	if n <= 0 {
		return
	}
	key := [2]string{kind, message}
	if i, ok := l.index[key]; ok {
		l.list[i].Count += n
		return
	}
	if len(l.list) >= l.max {
		l.dropped++
		return
	}
	l.index[key] = len(l.list)
	l.list = append(l.list, Warning{kind, message, n})
}

// List returns the warnings in the order they were first added. When some
// were dropped, a last warning says how many.
func (l *Log) List() []Warning {
	out := append([]Warning(nil), l.list...)
	if l.dropped > 0 {
		out = append(out, Warning{WarnLimit, "further warnings were dropped", l.dropped})
	}
	return out
}
