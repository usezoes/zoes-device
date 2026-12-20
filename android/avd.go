package android

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mingo023/zoes-device/device"
)

// avdPrefix marks the id of an emulator that isn't running, which has no adb serial yet.
const avdPrefix = "avd:"

// avdName is how an AVD's name reads: underscores as spaces. AVD names can't hold spaces, so avdOf undoes it.
func avdName(avd string) string { return strings.ReplaceAll(avd, "_", " ") }

func avdOf(name string) string { return strings.ReplaceAll(name, " ", "_") }

func offlineAVDs(ctx context.Context, running map[string]bool) []device.Info {
	out, err := command(ctx, "emulator", "-list-avds").Output()
	if err != nil {
		return nil
	}
	var infos []device.Info
	for _, avd := range parseAVDs(string(out)) {
		if running[avd] {
			continue
		}
		infos = append(infos, device.Info{ID: avdPrefix + avd, Name: avdName(avd), Platform: device.Android, Kind: device.Emulator, OS: avdVersion(avd)})
	}
	return infos
}

// parseAVDs reads `emulator -list-avds`: one name a line, skipping the emulator's own log lines.
func parseAVDs(out string) []string {
	var avds []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.ContainsAny(line, " |:") {
			avds = append(avds, line)
		}
	}
	return avds
}

func avdVersion(avd string) string {
	config, err := os.ReadFile(filepath.Join(avdDir(avd), "config.ini"))
	if err != nil {
		return ""
	}
	return androidVersion(string(config))
}

var apiLevel = regexp.MustCompile(`image\.sysdir\.1\s*=\s*system-images/android-(\d+)`)

func androidVersion(config string) string {
	m := apiLevel.FindStringSubmatch(config)
	if m == nil {
		return ""
	}
	api, _ := strconv.Atoi(m[1])
	return release(api)
}

// release is the version of Android with this API level.
func release(api int) string {
	// Android 13 is API 33, and each version since is one API level on; earlier ones don't map evenly.
	if api >= 33 {
		return strconv.Itoa(api - 20)
	}
	return fmt.Sprintf("API %d", api)
}

// launch is an emulator this process started.
type launch struct {
	exited chan struct{}
	output *tail
	// before is the devices adb listed as it started, which aren't it.
	before []listedDevice
}

// launches holds the AVDs whose emulator this process started and which haven't exited, so each starts once.
var (
	launchMu sync.Mutex
	launches = map[string]*launch{}
)

const (
	bootTimeout = 3 * time.Minute
	// unauthorizedFor is how long an emulator may refuse this machine's adb key before booting it is given up: one
	// still starting does for a moment.
	unauthorizedFor = 30 * time.Second
)

// start runs avd's emulator, or joins the one this process already runs.
func start(ctx context.Context, avd string) (*launch, error) {
	launchMu.Lock()
	defer launchMu.Unlock()
	if l := launches[avd]; l != nil {
		return l, nil
	}
	out, _ := adb(ctx, "devices", "-l")
	l := &launch{exited: make(chan struct{}), output: &tail{}, before: parseDevices(string(out))}
	args := []string{"-avd", avd, "-no-window", "-no-boot-anim"}
	var display []string
	if runtime.GOOS == "linux" && getenv("DISPLAY") == "" {
		// One set to draw with the graphics card gets the session's display to reach it through.
		if drawsWithCard(avd) {
			display = sessionDisplay(ctx)
		}
		if display == nil {
			// With no display to open, the emulator hangs looking for a GPU on one.
			args = append(args, "-gpu", "swiftshader_indirect")
		}
	}
	cmd := command(context.Background(), "emulator", args...)
	cmd.Env = append(cmd.Env, display...)
	cmd.Stdout, cmd.Stderr = l.output, l.output
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("couldn't start %s: %w", avdName(avd), err)
	}
	launches[avd] = l
	go func() {
		_ = cmd.Wait()
		launchMu.Lock()
		delete(launches, avd)
		launchMu.Unlock()
		close(l.exited)
	}()
	return l, nil
}

// whyExited is the emulator's own reason for stopping, from what it printed, or "".
func whyExited(out string) string {
	why := ""
	for _, line := range strings.Split(out, "\n") {
		level, text, ok := strings.Cut(line, "|")
		if ok && (strings.Contains(level, "ERROR") || strings.Contains(level, "FATAL")) {
			why = strings.TrimSpace(text)
		}
	}
	return why
}

func (b Backend) boot(ctx context.Context, avd string) (device.Info, error) {
	ctx, cancel := context.WithTimeout(ctx, bootTimeout)
	defer cancel()
	l, err := start(ctx, avd)
	if err != nil {
		return device.Info{}, err
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var refused time.Time
	for {
		out, _ := adb(ctx, "devices", "-l")
		listed := parseDevices(string(out))
		for _, d := range listed {
			if d.state != "device" || !strings.HasPrefix(d.serial, "emulator-") {
				continue
			}
			if info := describe(ctx, d); info.Name == avdName(avd) && booted(ctx, info.ID) {
				return info, nil
			}
		}
		if !l.refused(listed) {
			refused = time.Time{}
		} else if refused.IsZero() {
			refused = time.Now()
		} else if time.Since(refused) > unauthorizedFor {
			return device.Info{}, fmt.Errorf("%s doesn't accept this machine's adb key; start it from Android Studio and allow USB debugging, or wipe its data", avdName(avd))
		}
		select {
		case <-l.exited:
			if why := whyExited(l.output.String()); why != "" {
				return device.Info{}, fmt.Errorf("%s didn't start: %s", avdName(avd), why)
			}
			return device.Info{}, fmt.Errorf("%s stopped while starting", avdName(avd))
		case <-ctx.Done():
			return device.Info{}, fmt.Errorf("%s didn't finish starting: %w", avdName(avd), ctx.Err())
		case <-tick.C:
		}
	}
}

// refused says whether an emulator that came up since l started takes no commands from this machine. Which AVD it is
// can't be asked of it.
func (l *launch) refused(listed []listedDevice) bool {
	return slices.ContainsFunc(listed, func(d listedDevice) bool {
		known := slices.ContainsFunc(l.before, func(b listedDevice) bool { return b.serial == d.serial })
		return !known && d.state == "unauthorized" && strings.HasPrefix(d.serial, "emulator-")
	})
}

func booted(ctx context.Context, serial string) bool {
	out, err := adbShell(ctx, serial, "getprop sys.boot_completed")
	return err == nil && strings.TrimSpace(string(out)) == "1"
}
