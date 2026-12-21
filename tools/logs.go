package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/mingo023/zoes-device/device"
)

// maxText is the most of one line an agent gets: some apps log whole responses.
const maxText = 1000

type logArgs struct {
	App      string `json:"app"`
	Level    string `json:"level"`
	Contains string `json:"contains"`
	Minutes  int    `json:"minutes"`
	Limit    int    `json:"limit"`
}

func (t *toolset) logs(ctx context.Context, args json.RawMessage) (any, error) {
	var a logArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, err
	}
	return t.with(ctx, args, "", func(ctx context.Context, s device.Session) (any, error) {
		l, ok := s.(device.Logs)
		if !ok {
			return nil, device.ErrUnsupported
		}
		if a.App == "" {
			front, err := inFront(ctx, s)
			if err != nil {
				return nil, err
			}
			if front.Home {
				return nil, fmt.Errorf("the home screen is in front; open the app, or pass app")
			}
			a.App = front.ID
		}
		return readLog(ctx, l, a)
	})
}

// readLog is the last of a log, as text.
func readLog(ctx context.Context, l device.Logs, a logArgs) (string, error) {
	// What an agent sends isn't held to the schema: below one is not asked for.
	limit, minutes := 100, 5
	if a.Limit > 0 {
		limit = min(500, a.Limit)
	}
	if a.Minutes > 0 {
		minutes = min(60, a.Minutes)
	}
	app, of := a.App, a.App+"'s log"
	if app == "*" {
		app, of = "", "The device's log"
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	var lines []string
	earlier, wanted := 0, device.Wanted(a.Level, a.Contains)
	err := l.Logs(ctx, device.LogAsk{App: app, Since: time.Now().Add(-time.Duration(minutes) * time.Minute)}, func(l device.Line) {
		if !wanted(l) {
			return
		}
		if len(lines) == limit {
			lines = lines[1:]
			earlier++
		}
		from := l.Tag
		if app == "" {
			from = strings.TrimSpace(l.App + " " + l.Tag)
		}
		lines = append(lines, fmt.Sprintf("%s %s %s: %s", time.UnixMilli(l.At).Format("15:04:05.000"), l.Level, from, clip(l.Text)))
	})
	if err != nil {
		return "", err
	}
	head := fmt.Sprintf("%s, last %d min", of, minutes)
	switch {
	case len(lines) == 0:
		return head + ": nothing that matches.", nil
	case earlier > 0:
		head += fmt.Sprintf(", %d earlier lines left out", earlier)
	}
	return head + ":\n" + strings.Join(lines, "\n"), nil
}

func clip(text string) string {
	if r := []rune(text); len(r) > maxText {
		return string(r[:maxText]) + "…"
	}
	return text
}

func (t *toolset) crashes(ctx context.Context, args json.RawMessage) (any, error) {
	var a struct{ App string }
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, err
	}
	return t.with(ctx, args, "", func(ctx context.Context, s device.Session) (any, error) {
		l, ok := s.(device.Logs)
		if !ok {
			return nil, device.ErrUnsupported
		}
		all, err := l.Crashes(ctx)
		if err != nil {
			return nil, err
		}
		return tellCrashes(all, a.App), nil
	})
}

// tellCrashes is the last ten crashes as text, with the newest one's stack.
func tellCrashes(all []device.Crash, app string) string {
	var b strings.Builder
	n := 0
	for _, c := range all {
		if app != "" && c.App != app || n == 10 {
			continue
		}
		fmt.Fprintf(&b, "%s %s: %s\n", time.UnixMilli(c.At).Format("2006-01-02 15:04:05"), c.App, c.What)
		if c.Where != "" {
			fmt.Fprintf(&b, "  in %s\n", c.Where)
		}
		if n == 0 {
			for _, f := range c.Stack {
				fmt.Fprintf(&b, "    %s\n", f)
			}
		}
		n++
	}
	if n == 0 {
		return "No crash."
	}
	return b.String()
}
