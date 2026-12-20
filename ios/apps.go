package ios

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/mingo023/zoes-device/device"
	pb "github.com/mingo023/zoes-device/internal/idbpb"
)

var _ device.Apps = (*session)(nil)

const (
	springBoardID = "com.apple.springboard"
	// frontPredicate matches the lines SpringBoard logs when an app comes in front and when a transition to an app or
	// the home screen completes. The first alone misses an app that was already in the foreground state, and logs
	// nothing for the home screen except widget hosts.
	frontPredicate = `process == "SpringBoard" AND (eventMessage CONTAINS "Setting process visibility to: Foreground" OR ` +
		`eventMessage CONTAINS "Visible UI change seen by Main Workspace Transaction: transition to ")`
)

// output runs a command and returns its stdout; a failure carries what it said on stderr.
func output(ctx context.Context, stdin io.Reader, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = stdin
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return out, fmt.Errorf("%w: %s", err, msg)
		}
	}
	return out, err
}

type installedApp struct {
	ID, Name, Version, Path string
	// User is whether someone installed it, rather than Apple.
	User bool
}

// parseListApps reads `simctl listapps` after plutil has turned its property list into JSON.
func parseListApps(b []byte) (map[string]installedApp, error) {
	var plist map[string]map[string]any
	if err := json.Unmarshal(b, &plist); err != nil {
		return nil, fmt.Errorf("unreadable app list: %w", err)
	}
	apps := make(map[string]installedApp, len(plist))
	for id, v := range plist {
		str := func(key string) string { s, _ := v[key].(string); return s }
		apps[id] = installedApp{ID: id,
			Name:    first(str("CFBundleDisplayName"), str("CFBundleName"), id),
			Version: first(str("CFBundleShortVersionString"), str("CFBundleVersion")),
			Path:    str("Path"),
			User:    str("ApplicationType") == "User"}
	}
	return apps, nil
}

func first(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

func (s *session) installed(ctx context.Context) (map[string]installedApp, error) {
	list, err := output(ctx, nil, "xcrun", "simctl", "listapps", s.info.ID)
	if err != nil {
		return nil, fmt.Errorf("simctl listapps: %w", err)
	}
	js, err := output(ctx, bytes.NewReader(list), "plutil", "-convert", "json", "-o", "-", "-")
	if err != nil {
		return nil, fmt.Errorf("plutil: %w", err)
	}
	return parseListApps(js)
}

// processes is what launchd runs in the simulator: the bundle id of each app by its pid, and SpringBoard's pid.
type processes struct {
	apps        map[int]string
	springBoard int
}

var launchdApp = regexp.MustCompile(`^(\d+)\s+\S+\s+UIKitApplication:([^\[\s]+)`)

func parseLaunchctl(out string) processes {
	p := processes{apps: map[int]string{}}
	for _, line := range strings.Split(out, "\n") {
		if m := launchdApp.FindStringSubmatch(line); m != nil {
			pid, _ := strconv.Atoi(m[1])
			p.apps[pid] = m[2]
			continue
		}
		f := strings.Fields(line)
		if len(f) == 3 && f[2] == "com.apple.SpringBoard" {
			p.springBoard, _ = strconv.Atoi(f[0])
		}
	}
	return p
}

func (p processes) pidOf(e frontEvent) int {
	if e.home {
		return p.springBoard
	}
	for pid, bundle := range p.apps {
		if bundle == e.bundle {
			return pid
		}
	}
	return 0
}

func (s *session) processes(ctx context.Context) (processes, error) {
	out, err := output(ctx, nil, "xcrun", "simctl", "spawn", s.info.ID, "launchctl", "list")
	if err != nil {
		return processes{}, fmt.Errorf("launchctl list: %w", err)
	}
	return parseLaunchctl(string(out)), nil
}

// frontEvent is a change of the app in front, read from SpringBoard's log.
type frontEvent struct {
	bundle string
	pid    int
	home   bool
}

var (
	foregroundLine = regexp.MustCompile(`\[app<([^>]+)>:(\d+)\] Setting process visibility to: Foreground`)
	transitionLine = regexp.MustCompile(`transition to (\S+) \(SB interface`)
	// notApps are the processes SpringBoard also logs as foreground, such as widget and extension hosts; they never
	// are what someone sees as the app in front.
	notApps = regexp.MustCompile(`(?i)(WidgetRenderer|ExtensionHost|\.extension(\.|$)|Service|PlaceholderApp|InCallUI|CallUI|com\.apple\.purplebuddy|com\.apple\.chrono|com\.apple\.shuttle|com\.apple\.usernotificationsui)`)
)

func parseFront(msg string) (frontEvent, bool) {
	if m := transitionLine.FindStringSubmatch(msg); m != nil {
		switch {
		case m[1] == "HomeScreen":
			return frontEvent{home: true}, true
		case strings.Contains(m[1], ".") && !notApps.MatchString(m[1]):
			return frontEvent{bundle: m[1]}, true
		}
		return frontEvent{}, false
	}
	m := foregroundLine.FindStringSubmatch(msg)
	if m == nil || notApps.MatchString(m[1]) {
		return frontEvent{}, false
	}
	pid, _ := strconv.Atoi(m[2])
	return frontEvent{bundle: m[1], pid: pid}, true
}

// frontApp is the app in front right now. SpringBoard's log tells only of changes, so a watcher starts from the
// owner of the accessibility tree's root.
func (s *session) frontApp(ctx context.Context) (frontEvent, error) {
	pid, err := s.rootPID(ctx)
	if err != nil {
		return frontEvent{}, err
	}
	p, err := s.processes(ctx)
	if err != nil {
		return frontEvent{}, err
	}
	if pid == p.springBoard {
		return frontEvent{home: true, pid: pid}, nil
	}
	if bundle, ok := p.apps[pid]; ok && !notApps.MatchString(bundle) {
		return frontEvent{bundle: bundle, pid: pid}, nil
	}
	return frontEvent{}, errors.New("the app in front isn't one that can be named")
}

// app names an event's app from the installed list; an app the list lacks keeps its bundle id as its name. A
// transition's log line names no process, so launchd supplies it.
func (s *session) app(ctx context.Context, e frontEvent) device.App {
	if e.pid == 0 {
		if p, err := s.processes(ctx); err == nil {
			e.pid = p.pidOf(e)
		}
	}
	if e.home {
		return device.App{ID: springBoardID, Name: "Home", PID: e.pid, Home: true}
	}
	app := device.App{ID: e.bundle, Name: e.bundle, PID: e.pid}
	if list, err := s.installed(ctx); err == nil {
		if in, ok := list[e.bundle]; ok {
			app.Name, app.Version = in.Name, in.Version
		}
	}
	return app
}

func (s *session) WatchApps(ctx context.Context) (<-chan device.App, error) {
	cmd := exec.CommandContext(ctx, "xcrun", "simctl", "spawn", s.info.ID, "log", "stream",
		"--style", "ndjson", "--level", "info", "--predicate", frontPredicate)
	// A kill would leave the log stream, which simctl started, running in the simulator.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 2 * time.Second
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("couldn't follow SpringBoard's log: %w", err)
	}
	ch := make(chan device.App, 4)
	go func() {
		defer close(ch)
		defer cmd.Wait()
		var last string
		send := func(e frontEvent) bool {
			app := s.app(ctx, e)
			if app.ID == last {
				return true
			}
			last = app.ID
			select {
			case ch <- app:
				return true
			case <-ctx.Done():
				return false
			}
		}
		// The log stream is already running, so a change during the lookup waits in the pipe.
		if e, err := s.frontApp(ctx); err == nil && !send(e) {
			return
		}
		r := bufio.NewReader(stdout)
		for {
			line, err := r.ReadBytes('\n')
			if e, ok := parseLogLine(line); ok && !send(e) {
				return
			}
			if err != nil {
				return
			}
		}
	}()
	return ch, nil
}

func parseLogLine(line []byte) (frontEvent, bool) {
	var l struct {
		EventMessage string `json:"eventMessage"`
	}
	if json.Unmarshal(line, &l) != nil {
		return frontEvent{}, false
	}
	return parseFront(l.EventMessage)
}

// rootPID is the process that owns the root of the accessibility tree, which is the app in front.
func (s *session) rootPID(ctx context.Context) (int, error) {
	r, err := s.c.AccessibilityInfo(ctx, &pb.AccessibilityInfoRequest{Format: pb.AccessibilityInfoRequest_LEGACY})
	if err != nil {
		return 0, err
	}
	els, err := parseAX([]byte(r.GetJson()))
	if err != nil {
		return 0, err
	}
	if len(els) == 0 {
		return 0, errors.New("empty accessibility tree")
	}
	return els[0].PID, nil
}

// pngWidth reads a PNG's width, and whether Apple has crushed it: such a PNG starts with a CgBI chunk, and its
// pixels are in an order browsers don't decode.
func pngWidth(b []byte) (width int, crushed, ok bool) {
	if len(b) < 24 || string(b[1:4]) != "PNG" {
		return 0, false, false
	}
	switch string(b[12:16]) {
	case "CgBI":
		return 0, true, true
	case "IHDR":
		return int(binary.BigEndian.Uint32(b[16:20])), false, true
	}
	return 0, false, false
}

func (s *session) AppIcon(ctx context.Context, id string) ([]byte, error) {
	list, err := s.installed(ctx)
	if err != nil {
		return nil, err
	}
	app, ok := list[id]
	if !ok || app.Path == "" {
		return nil, device.ErrNotFound
	}
	return largestIcon(app.Path)
}

// largestIcon is the biggest AppIcon*.png in an app bundle that a browser can show.
func largestIcon(bundle string) ([]byte, error) {
	files, err := os.ReadDir(bundle)
	if err != nil {
		return nil, device.ErrNotFound
	}
	var best []byte
	bestWidth := 0
	for _, f := range files {
		if !strings.HasPrefix(f.Name(), "AppIcon") || !strings.HasSuffix(f.Name(), ".png") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(bundle, f.Name()))
		if err != nil {
			continue
		}
		w, crushed, ok := pngWidth(b)
		if ok && !crushed && w > bestWidth {
			best, bestWidth = b, w
		}
	}
	if best == nil {
		return nil, device.ErrNotFound
	}
	return best, nil
}

func (s *session) Usage(ctx context.Context, app device.App) (device.Usage, error) {
	if app.PID <= 0 {
		return device.Usage{}, device.ErrNotFound
	}
	out, err := exec.CommandContext(ctx, "ps", "-o", "%cpu=,rss=", "-p", strconv.Itoa(app.PID)).Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return device.Usage{}, device.ErrNotFound
		}
		return device.Usage{}, err
	}
	return parsePS(string(out))
}

// parsePS reads `ps -o %cpu=,rss=`: percent of a core, then resident kilobytes.
func parsePS(out string) (device.Usage, error) {
	f := strings.Fields(out)
	if len(f) != 2 {
		return device.Usage{}, device.ErrNotFound
	}
	cpu, err := strconv.ParseFloat(f[0], 64)
	if err != nil {
		return device.Usage{}, err
	}
	kb, err := strconv.Atoi(f[1])
	if err != nil {
		return device.Usage{}, err
	}
	return device.Usage{CPU: cpu, MemMB: kb / 1024}, nil
}
