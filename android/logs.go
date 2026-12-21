package android

import (
	"bufio"
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mingo023/zoes-device/device"
)

var _ device.Logs = (*session)(nil)

// entry is one line as logcat writes it in the formats threadtime and epoch together.
type entry struct {
	at        int64
	pid       int
	level     string
	tag, text string
}

var (
	logLine = regexp.MustCompile(`^\s*(\d+)\.(\d{3})\d*\s+(\d+)\s+\d+\s+([VDIWEFA])\s(.*?)\s*: ?(.*)$`)
	// started is how the system says which app a process is, which is all that names one already gone.
	started = regexp.MustCompile(`^Start proc (\d+):([\w.:-]+)/`)
)

var logLevels = map[string]string{"V": "debug", "D": "debug", "I": "info", "W": "warn", "E": "error", "F": "fatal", "A": "fatal"}

const logFormat = "-v threadtime -v epoch"

func parseEntry(line string) (entry, bool) {
	m := logLine.FindStringSubmatch(line)
	if m == nil {
		return entry{}, false
	}
	sec, _ := strconv.ParseInt(m[1], 10, 64)
	ms, _ := strconv.ParseInt(m[2], 10, 64)
	pid, _ := strconv.Atoi(m[3])
	return entry{sec*1000 + ms, pid, logLevels[m[4]], m[5], strings.TrimRight(m[6], "\r")}, true
}

// processes names each process by the app it is.
type processes map[int]string

func parseProcesses(ps string) processes {
	out := processes{}
	for line := range strings.Lines(ps) {
		if f := strings.Fields(line); len(f) == 2 {
			if pid, err := strconv.Atoi(f[0]); err == nil {
				out[pid] = f[1]
			}
		}
	}
	return out
}

// read is e as a line of its app, learning from it which app a process is.
func (p processes) read(e entry) device.Line {
	if m := started.FindStringSubmatch(e.text); m != nil && e.tag == "ActivityManager" {
		pid, _ := strconv.Atoi(m[1])
		p[pid] = m[2]
	}
	return device.Line{At: e.at, Level: e.level, App: p[e.pid], Tag: e.tag, Text: e.text}
}

// isOf reports whether process is app's: its own, or one it named after itself.
func isOf(process, app string) bool {
	return app == "" || process == app || strings.HasPrefix(process, app+":")
}

func (s *session) Logs(ctx context.Context, q device.LogAsk, on func(device.Line)) error {
	ps, err := adbShell(ctx, s.info.ID, "ps -A -o PID,NAME")
	if err != nil {
		return err
	}
	names := parseProcesses(string(ps))
	from := "-t"
	if q.Follow {
		from = "-T"
	}
	// Read from the start of the log and not from q.Since, for what it says of which process was which app.
	cmd := command(ctx, "adb", "-s", s.info.ID, "logcat", "-b", "main,system,crash", "-v", "threadtime", "-v", "epoch", from, "0.000")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	lines := bufio.NewScanner(out)
	lines.Buffer(nil, 1<<20)
	since := q.Since.UnixMilli()
	for lines.Scan() {
		e, ok := parseEntry(lines.Text())
		if !ok {
			continue
		}
		if l := names.read(e); e.at >= since && isOf(l.App, q.App) {
			on(l)
		}
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return cmp.Or(lines.Err(), err)
}

func (s *session) Crashes(ctx context.Context) ([]device.Crash, error) {
	out, err := adbShell(ctx, s.info.ID, "logcat -d -b crash "+logFormat+"; logcat -d -b system "+logFormat+" ActivityManager:E '*:S'")
	if err != nil {
		return nil, err
	}
	return parseCrashes(string(out)), nil
}

var (
	crashedApp   = regexp.MustCompile(`^Process: ([\w.:-]+), PID: \d+`)
	nativeApp    = regexp.MustCompile(`>>> (\S+) <<<`)
	nativeSignal = regexp.MustCompile(`^signal \d+ \((\w+)\)`)
	hung         = regexp.MustCompile(`^ANR in ([\w.:-]+)`)
	nativeFrame  = regexp.MustCompile(`^\s*#\d+ pc \S+\s+(.*)$`)
)

// parseCrashes reads what the log says of apps that died: a Java exception, a native signal, or an app not answering.
// Each is a run of lines by one process; a new one starts where its first line is.
func parseCrashes(log string) []device.Crash {
	var all []*death
	open := map[string]*death{}
	begin := func(key string, e entry) *death {
		c := &death{device.Crash{ID: fmt.Sprintf("%d-%d", e.at, e.pid), At: e.at}}
		all = append(all, c)
		open[key] = c
		return c
	}
	for line := range strings.Lines(log) {
		e, ok := parseEntry(strings.TrimRight(line, "\r\n"))
		if !ok {
			continue
		}
		key := fmt.Sprint(e.tag, e.pid)
		c := open[key]
		switch e.tag {
		case "AndroidRuntime":
			if strings.HasPrefix(e.text, "FATAL EXCEPTION") {
				begin(key, e)
			} else if c != nil {
				c.java(e.text)
			}
		case "DEBUG":
			if strings.HasPrefix(e.text, "*** ***") {
				begin(key, e)
			} else if c != nil {
				c.native(e.text)
			}
		case "ActivityManager":
			if m := hung.FindStringSubmatch(e.text); m != nil {
				c = begin(key, e)
				c.App, c.Hang, c.What = m[1], true, "The app stopped answering"
			} else if why, ok := strings.CutPrefix(e.text, "Reason: "); ok && c != nil {
				c.What = "The app stopped answering: " + why
			}
		}
	}
	out := []device.Crash{}
	for _, c := range all {
		if c.App == "" || c.What == "" {
			continue
		}
		c.Where = ownFrame(c.Stack, c.App)
		out = append(out, c.Crash)
	}
	slices.SortStableFunc(out, func(a, b device.Crash) int { return cmp.Compare(b.At, a.At) })
	return out
}

// death is a crash as its lines are read.
type death struct{ device.Crash }

func (c *death) frame(text string) {
	if len(c.Stack) < device.MaxStack {
		c.Stack = append(c.Stack, text)
	}
}

// java takes a line of an uncaught exception. The one it was caused by says more than the one that wrapped it.
func (c *death) java(text string) {
	if m := crashedApp.FindStringSubmatch(text); m != nil {
		c.App = m[1]
		return
	}
	at, isFrame := strings.CutPrefix(strings.TrimSpace(text), "at ")
	cause, isCause := strings.CutPrefix(text, "Caused by: ")
	switch {
	case isFrame:
		c.frame(at)
	case isCause:
		c.What = cause
		c.frame(text)
	case c.What == "":
		c.What = text
	case len(c.Stack) == 0 && strings.TrimSpace(text) != "":
		c.What += "\n" + text
	}
}

func (c *death) native(text string) {
	if m := nativeApp.FindStringSubmatch(text); m != nil {
		c.App = m[1]
	} else if m := nativeSignal.FindStringSubmatch(text); m != nil {
		c.What = cmp.Or(c.What, m[1])
	} else if why, ok := strings.CutPrefix(text, "Abort message: "); ok {
		c.What = strings.Trim(why, "'")
	} else if m := nativeFrame.FindStringSubmatch(text); m != nil {
		c.frame(m[1])
	}
}

// platform is the code every app's stack goes through.
var platform = []string{"java.", "javax.", "android.", "androidx.", "kotlin.", "kotlinx.", "com.android.", "dalvik.", "libcore.", "/apex/", "/system/", "/vendor/"}

// ownFrame is the first frame of the app's own code: one named as the app is, else the first that isn't the platform's.
// What is the last cause's, so its frames are looked through before those of what wrapped it.
func ownFrame(stack []string, app string) string {
	name, _, _ := strings.Cut(app, ":")
	cause := stack
	for i := len(stack) - 1; i >= 0; i-- {
		if isCause(stack[i]) {
			cause = stack[i:]
			break
		}
	}
	for _, frames := range [][]string{cause, stack} {
		for _, f := range frames {
			// What a cause says may name a file of the app's, and is no place in its code.
			if !isCause(f) && (strings.HasPrefix(f, name+".") || strings.Contains(f, "/"+name)) {
				return f
			}
		}
	}
	for _, frames := range [][]string{cause, stack} {
		for _, f := range frames {
			if !isCause(f) && !slices.ContainsFunc(platform, func(p string) bool { return strings.HasPrefix(f, p) }) {
				return f
			}
		}
	}
	return ""
}

func isCause(frame string) bool { return strings.HasPrefix(frame, "Caused by: ") }
