package ios

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/mingo023/zoes-device/device"
)

var _ device.Logs = (*session)(nil)

var bundlePattern = regexp.MustCompile(`^[A-Za-z0-9][\w.-]{0,254}$`)

// logEntry is a line of `log` in its ndjson style.
type logEntry struct {
	Type      string `json:"messageType"`
	Timestamp string `json:"timestamp"`
	Message   string `json:"eventMessage"`
	Subsystem string `json:"subsystem"`
	Category  string `json:"category"`
	Process   string `json:"processImagePath"`
}

var macLevels = map[string]string{"Debug": "debug", "Info": "info", "Default": "info", "Error": "error", "Fault": "fatal"}

const logTime, crashTime = "2006-01-02 15:04:05.000000-0700", "2006-01-02 15:04:05.0000 -0700"

func parseLog(line []byte, app string) (device.Line, bool) {
	var e logEntry
	if json.Unmarshal(line, &e) != nil || macLevels[e.Type] == "" {
		return device.Line{}, false
	}
	at, err := time.Parse(logTime, e.Timestamp)
	if err != nil {
		return device.Line{}, false
	}
	return device.Line{At: at.UnixMilli(), Level: macLevels[e.Type], App: cmp.Or(app, filepath.Base(e.Process)), Tag: e.Category, Text: e.Message}, true
}

// predicate picks the lines worth reading. In an app's process most are Apple's frameworks talking, some hundred a
// second, so an app's are the ones its own code wrote; NSLog writes from Foundation and under no name. Of the whole
// device it is every installed app's, and what went wrong anywhere.
func predicate(dir string) string {
	const nslog = `(senderImagePath ENDSWITH "/Foundation" AND NOT subsystem BEGINSWITH "com.apple")`
	if dir == "" {
		return `(processImagePath CONTAINS "/Containers/Bundle/Application/" AND (senderImagePath CONTAINS "/Containers/Bundle/Application/" OR ` + nslog + `)) OR messageType == error OR messageType == fault`
	}
	in := fmt.Sprintf(`CONTAINS "/%s/"`, strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(dir))
	return fmt.Sprintf(`processImagePath %s AND (senderImagePath %s OR %s)`, in, in, nslog)
}

func (s *session) Logs(ctx context.Context, q device.LogAsk, on func(device.Line)) error {
	dir := ""
	if q.App != "" {
		if !bundlePattern.MatchString(q.App) {
			return errors.New("not an app's id")
		}
		path, err := output(ctx, nil, "xcrun", "simctl", "get_app_container", s.info.ID, q.App, "app")
		if err != nil {
			return err
		}
		dir = filepath.Base(strings.TrimSpace(string(path)))
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	log := func(ctx context.Context, on func(device.Line), args ...string) error {
		return lines(ctx, func(b []byte) {
			if l, ok := parseLog(b, q.App); ok {
				on(l)
			}
		}, "xcrun", append(append([]string{"simctl", "spawn", s.info.ID, "log"}, args...), "--style", "ndjson", "--predicate", predicate(dir))...)
	}
	// The live lines start first, so none falls between them and what was there already.
	live, done := make(chan device.Line, 4096), make(chan error, 1)
	if q.Follow {
		go func() {
			done <- log(ctx, func(l device.Line) {
				select {
				case live <- l:
				case <-ctx.Done():
				}
			}, "stream", "--level", "debug")
		}()
	}
	last := int64(0)
	past, stop := context.WithTimeout(ctx, time.Minute)
	err := log(past, func(l device.Line) { last = l.At; on(l) }, "show", "--info", "--debug", "--start", q.Since.Local().Format("2006-01-02 15:04:05"))
	stop()
	if !q.Follow || ctx.Err() != nil {
		return err
	}
	return follow(ctx, last, live, done, on)
}

// follow gives on the live lines later than last, the ones the log read back didn't have, until the stream ends.
func follow(ctx context.Context, last int64, live <-chan device.Line, done <-chan error, on func(device.Line)) error {
	pass := func(l device.Line) {
		if l.At > last {
			on(l)
		}
	}
	for {
		select {
		case l := <-live:
			pass(l)
		case err := <-done:
			// A stream that ended had written all its lines, and the last of them may still wait here.
			for len(live) > 0 && ctx.Err() == nil {
				pass(<-live)
			}
			return err
		}
	}
}

// lines runs name and gives on each line it prints, until it ends or ctx does.
func lines(ctx context.Context, on func([]byte), name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	// Asked to end, simctl ends what it spawned in the simulator; killed, it leaves that running.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	var errs strings.Builder
	cmd.Stderr = &errs
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	b := bufio.NewScanner(out)
	b.Buffer(nil, 4<<20)
	for b.Scan() {
		on(b.Bytes())
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if said := strings.TrimSpace(errs.String()); err != nil && said != "" {
		return errors.New(said[strings.LastIndex(said, "\n")+1:])
	}
	return err
}

// Crashes reads the reports macOS writes of what dies in a simulator, as of anything else on the Mac. They come some
// seconds after the app is gone, more on a busy Mac.
func (s *session) Crashes(context.Context) ([]device.Crash, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	files, _ := filepath.Glob(filepath.Join(home, "Library/Logs/DiagnosticReports/*.ips"))
	out := []device.Crash{}
	for _, f := range files {
		if st, err := os.Stat(f); err != nil || time.Since(st.ModTime()) > 24*time.Hour {
			continue
		}
		if r := readReport(f); r.device == s.info.ID {
			out = append(out, r.Crash)
		}
	}
	slices.SortStableFunc(out, func(a, b device.Crash) int { return cmp.Compare(b.At, a.At) })
	return out, nil
}

// report is a crash report read, and the simulator it is of: "" for one of the Mac's own.
type report struct {
	device.Crash
	device string
}

// reports are the crash reports read so far, by path: a report never changes.
var reports sync.Map

func readReport(path string) report {
	if r, ok := reports.Load(path); ok {
		return r.(report)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return report{}
	}
	r := parseReport(b)
	reports.Store(path, r)
	return r
}

type crashFrame struct {
	Image  int    `json:"imageIndex"`
	Offset int    `json:"imageOffset"`
	Symbol string `json:"symbol"`
	File   string `json:"sourceFile"`
	Line   int    `json:"sourceLine"`
}

// parseReport reads an .ips: a line of JSON about the report, then the report.
func parseReport(b []byte) report {
	head, body, _ := strings.Cut(string(b), "\n")
	var h struct {
		ID     string `json:"incident_id"`
		Bundle string `json:"bundleID"`
	}
	var v struct {
		Time      string `json:"captureTime"`
		Name      string `json:"procName"`
		Path      string `json:"procPath"`
		Coalition string `json:"coalitionName"`
		Exception struct{ Type, Signal string }
		// What the app's own runtime had to say, by the library that said it.
		Said     map[string][]string `json:"asi"`
		Faulting int                 `json:"faultingThread"`
		Uncaught []crashFrame        `json:"lastExceptionBacktrace"`
		Threads  []struct{ Frames []crashFrame }
		Images   []struct{ Name, Path string } `json:"usedImages"`
	}
	udid, ok := "", false
	if json.Unmarshal([]byte(head), &h) == nil && json.Unmarshal([]byte(body), &v) == nil {
		udid, ok = strings.CutPrefix(v.Coalition, "com.apple.CoreSimulator.SimDevice.")
	}
	// The system's own tools die there too, which is nothing of the user's.
	if !ok || !strings.Contains(v.Path, ".app/") {
		return report{}
	}
	at, _ := time.Parse(crashTime, v.Time)
	frames := v.Uncaught
	if len(frames) == 0 && v.Faulting >= 0 && v.Faulting < len(v.Threads) {
		frames = v.Threads[v.Faulting].Frames
	}
	c := device.Crash{ID: h.ID, At: at.UnixMilli(), App: cmp.Or(h.Bundle, v.Name)}
	before := ""
	for _, f := range frames {
		own, image := false, ""
		if f.Image >= 0 && f.Image < len(v.Images) {
			image, own = v.Images[f.Image].Name, strings.Contains(v.Images[f.Image].Path, ".app/")
		}
		text := cmp.Or(f.Symbol, fmt.Sprintf("0x%x", f.Offset))
		if f.File != "" {
			text += fmt.Sprintf(" (%s:%d)", f.File, f.Line)
		} else if image != "" {
			text += " [" + image + "]"
		}
		if own && c.Where == "" && f.Symbol != "" {
			c.Where = text
		} else if c.Where == "" && f.Symbol != "" {
			before = f.Symbol
		}
		if len(c.Stack) < device.MaxStack {
			c.Stack = append(c.Stack, text)
		}
	}
	var said []string
	for _, lines := range v.Said {
		said = append(said, lines...)
	}
	slices.Sort(said)
	if c.What = strings.TrimSpace(strings.Join(said, "\n")); c.What == "" {
		c.What = strings.TrimSpace(v.Exception.Type + " (" + v.Exception.Signal + ")")
		// What the app's code called as it died is the best word on why when nothing else is.
		if before != "" && c.Where != "" {
			c.What += " in " + before
		}
	}
	return report{c, udid}
}
