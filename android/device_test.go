package android

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mingo023/zoes-device/device"
)

// These tests need a booted device or emulator and run only with ZOES_DEVICE_ANDROID=1. ZOES_DEVICE_ANDROID_SERIAL
// picks the device when several are attached.

func openDevice(t *testing.T) device.Session {
	t.Helper()
	if os.Getenv("ZOES_DEVICE_ANDROID") == "" {
		t.Skip("set ZOES_DEVICE_ANDROID=1 to run against a device")
	}
	ctx := context.Background()
	var b Backend
	if err := b.Available(ctx); err != nil {
		t.Fatal(err)
	}
	infos, err := b.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, info := range infos {
		if want := os.Getenv("ZOES_DEVICE_ANDROID_SERIAL"); (want == "" || want == info.ID) && info.Booted {
			s, err := b.Open(ctx, info.ID)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { s.Close() })
			return s
		}
	}
	t.Skip("no booted device")
	return nil
}

func shell(t *testing.T, s device.Session, args ...string) string {
	t.Helper()
	out, err := exec.Command("adb", append([]string{"-s", s.Info().ID, "shell"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("adb shell %v: %v: %s", args, err, out)
	}
	return string(out)
}

func TestListShowsTheDevices(t *testing.T) {
	s := openDevice(t)
	infos, err := Backend{}.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, info := range infos {
		t.Logf("%+v", info)
	}
	if !slices.ContainsFunc(infos, func(i device.Info) bool { return i.ID == s.Info().ID && i.OS != "" && i.Name != "" }) {
		t.Fatalf("%s is missing its name or OS in %+v", s.Info().ID, infos)
	}
}

type streamStats struct {
	frames, keys int
	bytes        int
	gaps         []time.Duration
	elapsed      time.Duration
}

func (st streamStats) String() string {
	slices.Sort(st.gaps)
	pct := func(p float64) time.Duration {
		if len(st.gaps) == 0 {
			return 0
		}
		return st.gaps[int(float64(len(st.gaps)-1)*p)]
	}
	over := 0
	for _, g := range st.gaps {
		if g > 50*time.Millisecond {
			over++
		}
	}
	sec := st.elapsed.Seconds()
	return fmt.Sprintf("%d payloads, %.1f fps, gap p50 %v p95 %v max %v, %d gaps over 50ms, %d key frames, %.2f Mbps",
		st.frames, float64(st.frames)/sec, pct(.5).Round(time.Millisecond), pct(.95).Round(time.Millisecond),
		pct(1).Round(time.Millisecond), over, st.keys, float64(st.bytes)*8/sec/1e6)
}

func collect(t *testing.T, st device.Stream, d time.Duration) streamStats {
	t.Helper()
	var stats streamStats
	var last time.Time
	start := time.Now()
	timeout := time.After(d)
	for {
		select {
		case f, ok := <-st.Frames():
			if !ok {
				t.Fatalf("stream ended: %v", st.Err())
			}
			stats.frames++
			stats.bytes += len(f.Data)
			if f.Key {
				stats.keys++
				if !hasSPS(f.Data) {
					t.Fatal("key frame without SPS")
				}
			}
			if !last.IsZero() {
				stats.gaps = append(stats.gaps, f.At.Sub(last))
			}
			last = f.At
		case <-timeout:
			stats.elapsed = time.Since(start)
			return stats
		}
	}
}

// drive scrolls the screen until ctx ends: with `adb shell input swipe`, or with our own touches at 120 per second.
func drive(ctx context.Context, s device.Session, own bool) {
	if !own {
		for ctx.Err() == nil {
			exec.CommandContext(ctx, "adb", "-s", s.Info().ID, "shell", "input", "swipe", "540", "1800", "540", "600", "600").Run()
			exec.CommandContext(ctx, "adb", "-s", s.Info().ID, "shell", "input", "swipe", "540", "600", "540", "1800", "600").Run()
		}
		return
	}
	tick := time.NewTicker(time.Second / 120)
	defer tick.Stop()
	for ctx.Err() == nil {
		s.Touch(ctx, device.Touch{Phase: device.Down, X: .5, Y: .75})
		for i := 0; i <= 120 && ctx.Err() == nil; i++ {
			<-tick.C
			s.Touch(ctx, device.Touch{Phase: device.Move, X: .5, Y: .75 - .5*float64(i)/120})
		}
		s.Touch(ctx, device.Touch{Phase: device.Up, X: .5, Y: .25})
	}
}

func TestStreamsHoldTheirFrameRate(t *testing.T) {
	s := openDevice(t)
	openSettings(t, s)
	configs := []struct {
		bitrate int
		scale   float64
	}{{4_000_000, 1}, {1_500_000, .5}, {700_000, .33}}
	for _, c := range configs {
		for _, motion := range []string{"idle", "adb swipe", "own touch"} {
			t.Run(fmt.Sprintf("%.1fMbps scale %.2f %s", float64(c.bitrate)/1e6, c.scale, motion), func(t *testing.T) {
				st, err := s.OpenStream(context.Background(), device.StreamOptions{Bitrate: c.bitrate, Scale: c.scale, FPS: 60, KeyInterval: 2 * time.Second})
				if err != nil {
					t.Fatal(err)
				}
				defer st.Close()
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				if motion != "idle" {
					go drive(ctx, s, motion == "own touch")
				}
				t.Log(collect(t, st, 10*time.Second))
			})
		}
	}
}

func TestTwoStreamsRunAtOnce(t *testing.T) {
	s := openDevice(t)
	openSettings(t, s)
	opts := func(bitrate int, scale float64) device.StreamOptions {
		return device.StreamOptions{Bitrate: bitrate, Scale: scale, FPS: 60, KeyInterval: time.Second}
	}
	a, err := s.OpenStream(context.Background(), opts(4_000_000, 1))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := s.OpenStream(context.Background(), opts(700_000, .33))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go drive(ctx, s, true)

	done := make(chan streamStats)
	go func() { done <- collect(t, b, 5*time.Second) }()
	t.Log("first :", collect(t, a, 5*time.Second))
	t.Log("second:", <-done)

	a.Close()
	if _, ok := <-a.Frames(); ok {
		if _, ok := <-a.Frames(); ok {
			t.Log("the closed stream still had frames queued")
		}
	}
	t.Log("the second still runs:", collect(t, b, 2*time.Second))
}

func TestATapOpensASettingsRow(t *testing.T) {
	for _, rotation := range []string{"0", "1"} {
		t.Run("rotation "+rotation, func(t *testing.T) { tapSettingsRow(t, rotation) })
	}
}

func tapSettingsRow(t *testing.T, rotation string) {
	t.Helper()
	if os.Getenv("ZOES_DEVICE_ANDROID") == "" {
		t.Skip("set ZOES_DEVICE_ANDROID=1 to run against a device")
	}
	exec.Command("adb", "shell", "settings", "put", "system", "accelerometer_rotation", "0").Run()
	exec.Command("adb", "shell", "settings", "put", "system", "user_rotation", rotation).Run()
	t.Cleanup(func() {
		exec.Command("adb", "shell", "settings", "put", "system", "user_rotation", "0").Run()
		time.Sleep(2 * time.Second)
	})
	time.Sleep(time.Second)
	s := openDevice(t)
	openSettings(t, s)
	ctx := context.Background()
	els, err := s.UI(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var row *device.Element
	for i, el := range els {
		if el.Label == "Network & internet" {
			row = &els[i]
		}
	}
	if row == nil {
		t.Fatalf("no Network & internet row among %d elements", len(els))
	}
	x, y := row.Frame.X+row.Frame.W/2, row.Frame.Y+row.Frame.H/2
	for _, p := range []device.Phase{device.Down, device.Up} {
		if err := s.Touch(ctx, device.Touch{Phase: p, X: x, Y: y}); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(1500 * time.Millisecond)
	if top := shell(t, s, "dumpsys activity activities | grep -m1 topResumedActivity"); !strings.Contains(top, "SubSettings") {
		t.Fatalf("the tap didn't open the row: %s", top)
	}
	if err := s.Press(ctx, device.Home); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	if top := shell(t, s, "dumpsys activity activities | grep -m1 topResumedActivity"); !strings.Contains(strings.ToLower(top), "launcher") {
		t.Fatalf("Home didn't reach the launcher: %s", top)
	}
}

func TestTypedTextReachesAField(t *testing.T) {
	s := openDevice(t)
	openSettings(t, s)
	ctx := context.Background()
	els, err := s.UI(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, el := range els {
		if el.Label == "Search settings" || strings.HasSuffix(el.ID, "search_action_bar") {
			x, y := el.Frame.X+el.Frame.W/2, el.Frame.Y+el.Frame.H/2
			s.Touch(ctx, device.Touch{Phase: device.Down, X: x, Y: y})
			s.Touch(ctx, device.Touch{Phase: device.Up, X: x, Y: y})
			break
		}
	}
	time.Sleep(1500 * time.Millisecond)
	if err := s.Type(ctx, "wifi"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	els, err = s.UI(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(els, func(e device.Element) bool { return e.Label == "wifi" || e.Value == "wifi" }) {
		t.Fatalf("no field holds the typed text among %d elements", len(els))
	}
	s.Press(ctx, device.Back)
	s.Press(ctx, device.Home)
}

func TestScreenshotIsAPNGOfTheScreen(t *testing.T) {
	s := openDevice(t)
	png, err := s.Screenshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(png) < 1000 || string(png[1:4]) != "PNG" {
		t.Fatalf("not a PNG: %d bytes", len(png))
	}
	t.Logf("screen %+v, screenshot %d bytes", s.Screen(), len(png))
}

func TestCloseLeavesNothingBehind(t *testing.T) {
	s := openDevice(t)
	serial := s.Info().ID
	st, err := s.OpenStream(context.Background(), device.StreamOptions{Bitrate: 1_000_000, Scale: .5, FPS: 60})
	if err != nil {
		t.Fatal(err)
	}
	<-st.Frames()
	fwd, _ := exec.Command("adb", "-s", serial, "forward", "--list").Output()
	if !strings.Contains(string(fwd), "scrcpy_") {
		t.Fatalf("expected forwards while open, got %q", fwd)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	fwd, _ = exec.Command("adb", "-s", serial, "forward", "--list").Output()
	if strings.Contains(string(fwd), "scrcpy_") {
		t.Errorf("leaked forwards: %s", fwd)
	}
	ps, _ := exec.Command("adb", "-s", serial, "shell", "ps -A -o ARGS | grep com.genymobile | grep -v grep; ls /data/local/tmp | grep zoes-scrcpy").Output()
	if len(strings.TrimSpace(string(ps))) > 0 {
		t.Errorf("left on the device: %s", ps)
	}
	if err := st.Err(); err != nil {
		t.Errorf("a stream closed on request reports %v", err)
	}
}

func openSettings(t *testing.T, s device.Session) {
	t.Helper()
	shell(t, s, "am", "force-stop", "com.google.android.settings.intelligence")
	shell(t, s, "am", "force-stop", "com.android.settings")
	shell(t, s, "am", "start", "-W", "-a", "android.settings.SETTINGS")
	time.Sleep(time.Second)
}

func TestScreenFollowsRotation(t *testing.T) {
	if os.Getenv("ZOES_DEVICE_ANDROID") == "" {
		t.Skip("set ZOES_DEVICE_ANDROID=1 to run against a device")
	}
	rotate := func(s string) {
		exec.Command("adb", "shell", "settings", "put", "system", "accelerometer_rotation", "0").Run()
		exec.Command("adb", "shell", "settings", "put", "system", "user_rotation", s).Run()
	}
	t.Cleanup(func() { rotate("0"); time.Sleep(2 * time.Second) })
	exec.Command("adb", "shell", "am", "start", "-W", "-a", "android.settings.SETTINGS").Run() // the launcher stays upright
	rotate("1")
	time.Sleep(time.Second)
	s := openDevice(t)
	if sc := s.Screen(); sc.Width <= sc.Height {
		t.Fatalf("landscape screen reads %+v", sc)
	}
	st, err := s.OpenStream(context.Background(), device.StreamOptions{Bitrate: 1_000_000, Scale: .5, FPS: 60})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	<-st.Frames()
	rotate("0")
	deadline := time.Now().Add(10 * time.Second)
	for s.Screen().Width > s.Screen().Height && time.Now().Before(deadline) {
		select {
		case <-st.Frames():
		case <-time.After(100 * time.Millisecond):
		}
	}
	if sc := s.Screen(); sc.Width >= sc.Height {
		t.Fatalf("after turning back to portrait the screen reads %+v", sc)
	}
}

func TestAStreamWhoseServerDiesReportsIt(t *testing.T) {
	s := openDevice(t)
	st, err := s.OpenStream(context.Background(), device.StreamOptions{Bitrate: 1_000_000, Scale: .5, FPS: 60})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	<-st.Frames()
	exec.Command("adb", "-s", s.Info().ID, "shell", "pkill -f video=true").Run()
	for range st.Frames() {
	}
	if st.Err() == nil {
		t.Fatal("no error after the server died")
	}
	t.Log(st.Err())
	time.Sleep(time.Second)
	if fwd, _ := exec.Command("adb", "-s", s.Info().ID, "forward", "--list").Output(); strings.Count(string(fwd), "scrcpy_") != 1 {
		t.Errorf("the failed stream's forward is still there: %s", fwd)
	}
}

// An adb restart ends the server input goes through, while the device and whoever watches it carry on.
func TestInputWorksAgainAfterItsServerDies(t *testing.T) {
	s := openDevice(t)
	ctx := context.Background()
	shell(t, s, "am", "start", "-W", "-a", "android.settings.SETTINGS")
	exec.Command("adb", "-s", s.Info().ID, "shell", "pkill -f control=true").Run()
	time.Sleep(time.Second)
	if err := s.Press(ctx, device.Home); err != nil {
		t.Fatal(err)
	}
	for range 20 {
		if strings.Contains(shell(t, s, "dumpsys window | grep mCurrentFocus"), "auncher") {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatal("Home didn't reach the device")
}
