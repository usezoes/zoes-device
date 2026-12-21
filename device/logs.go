package device

import (
	"context"
	"slices"
	"strings"
	"time"
)

// Levels are a log line's levels, the least first.
var Levels = []string{"debug", "info", "warn", "error", "fatal"}

// Line is one line of a device's log. App is the app it came from, or its process where that is no app.
type Line struct {
	// At is in milliseconds since 1970, as a crash's is.
	At    int64  `json:"at"`
	Level string `json:"level"`
	App   string `json:"app,omitempty"`
	Tag   string `json:"tag,omitempty"`
	Text  string `json:"text"`
}

// LogAsk is which lines of a log are wanted: those of App, or of the whole device for "", from Since on. Follow goes on
// with new ones until the context ends.
type LogAsk struct {
	App    string
	Since  time.Time
	Follow bool
}

// Crash is an app that died, or stopped answering, which Hang says. What is the reason, Where the app's own code
// nearest to it, and Stack the frames of the thread it happened on.
type Crash struct {
	ID    string   `json:"id"`
	At    int64    `json:"at"`
	App   string   `json:"app"`
	Hang  bool     `json:"hang,omitempty"`
	What  string   `json:"what"`
	Where string   `json:"where,omitempty"`
	Stack []string `json:"stack,omitempty"`
}

// MaxStack is how many frames of a crash are kept: what went wrong is near the top.
const MaxStack = 40

// Logs reads what a device's apps log, and why they died.
type Logs interface {
	// Logs gives on each line asked for, the oldest first. It returns once those there are were read, or, following,
	// when ctx ends or the log does.
	Logs(ctx context.Context, q LogAsk, on func(Line)) error
	// Crashes are those the device still knows of, the newest first.
	Crashes(ctx context.Context) ([]Crash, error)
}

// Wanted picks the lines of at least level that say contains, ignoring case. Both may be empty.
func Wanted(level, contains string) func(Line) bool {
	least, contains := max(0, slices.Index(Levels, level)), strings.ToLower(contains)
	return func(l Line) bool {
		return slices.Index(Levels, l.Level) >= least && strings.Contains(strings.ToLower(l.Tag+" "+l.Text), contains)
	}
}
