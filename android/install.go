package android

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mingo023/zoes-device/device"
)

var _ device.Installer = (*session)(nil)

// installedScript prints "package:<id>" for each app the user installed, then "<id> <pid>" for those that run.
const installedScript = `l=$(pm list packages -3); echo "$l"; for p in $(echo "$l" | cut -d: -f2); do i=$(pidof -s $p) && echo "$p $i"; done; true`

// parseInstalled reads installedScript's output.
func parseInstalled(out string) []device.App {
	apps := []device.App{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if pkg, ok := strings.CutPrefix(line, "package:"); ok {
			if packageRe.MatchString(pkg) {
				apps = append(apps, device.App{ID: pkg, Name: appName(pkg)})
			}
			continue
		}
		pkg, pid, _ := strings.Cut(line, " ")
		if i := slices.IndexFunc(apps, func(a device.App) bool { return a.ID == pkg }); i >= 0 {
			apps[i].PID, _ = strconv.Atoi(pid)
		}
	}
	slices.SortFunc(apps, func(a, b device.App) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return apps
}

func (s *session) Installed(ctx context.Context) ([]device.App, error) {
	out, err := adbShell(ctx, s.info.ID, installedScript)
	if err != nil {
		return nil, err
	}
	return parseInstalled(string(out)), nil
}

// latestScript prints each package with when it was last installed.
const latestScript = `dumpsys package packages | grep -E '^  Package \[|lastUpdateTime='`

// parseLatest reads latestScript's output: the package installed last.
func parseLatest(out string) string {
	latest, at, pkg := "", "", ""
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, "Package ["); ok {
			pkg, _, _ = strings.Cut(rest, "]")
		} else if t, ok := strings.CutPrefix(line, "lastUpdateTime="); ok && t > at {
			latest, at = pkg, t
		}
	}
	return latest
}

func (s *session) Install(ctx context.Context, path string) (string, error) {
	if !strings.HasSuffix(strings.ToLower(path), ".apk") {
		return "", fmt.Errorf("%w: an Android device takes an .apk", device.ErrUnsupported)
	}
	// -t takes the test-only builds Android Studio makes.
	out, err := command(ctx, "adb", "-s", s.info.ID, "install", "-r", "-t", path).CombinedOutput()
	if err != nil {
		return "", errors.New(whyNotInstalled(string(out)))
	}
	// An .apk keeps its id in a binary manifest, so the device is asked which app has just come.
	out, err = adbShell(ctx, s.info.ID, latestScript)
	return parseLatest(string(out)), err
}

var failureRe = regexp.MustCompile(`Failure \[([A-Z_]+)(?:: (.*))?\]`)

// whyNotInstalled says in words the refusals a developer meets, and the rest as adb does.
func whyNotInstalled(out string) string {
	m := failureRe.FindStringSubmatch(out)
	if m == nil {
		lines := strings.Split(strings.TrimSpace(out), "\n")
		return "couldn't install it: " + strings.TrimSpace(lines[len(lines)-1])
	}
	switch m[1] {
	case "INSTALL_FAILED_UPDATE_INCOMPATIBLE":
		return "the one installed is signed with another key; uninstall it first"
	case "INSTALL_FAILED_VERSION_DOWNGRADE":
		return "the one installed is newer; uninstall it first"
	case "INSTALL_FAILED_NO_MATCHING_ABIS":
		return "it isn't built for this device's processor"
	case "INSTALL_FAILED_OLDER_SDK":
		return "it needs a newer Android than this device has"
	case "INSTALL_FAILED_INSUFFICIENT_STORAGE":
		return "the device is out of space"
	}
	return "couldn't install it: " + cmp.Or(m[2], m[1])
}

// onPackage runs a script on an app, whose id is checked since it becomes part of the script.
func (s *session) onPackage(ctx context.Context, pkg, script string) (string, error) {
	if !packageRe.MatchString(pkg) {
		return "", device.ErrNotFound
	}
	out, err := adbShell(ctx, s.info.ID, strings.ReplaceAll(script, "$APP", pkg))
	return strings.TrimSpace(string(out)), err
}

func (s *session) Launch(ctx context.Context, id string) error {
	out, err := s.onPackage(ctx, id, `a=$(cmd package resolve-activity --brief -a android.intent.action.MAIN -c android.intent.category.LAUNCHER $APP | tail -n1); case "$a" in */*) am start -n "$a" 2>&1;; *) echo none;; esac`)
	switch {
	case err != nil:
		return err
	case out == "none":
		return fmt.Errorf("%s isn't installed, or has no screen to open", id)
	}
	if _, why, bad := strings.Cut(out, "Error: "); bad {
		return errors.New(why)
	}
	return nil
}

func (s *session) Terminate(ctx context.Context, id string) error {
	_, err := s.onPackage(ctx, id, `am force-stop $APP`)
	return err
}

func (s *session) Uninstall(ctx context.Context, id string) error {
	out, err := s.onPackage(ctx, id, `pm uninstall $APP 2>&1; true`)
	if err == nil && !strings.Contains(out, "Success") {
		return fmt.Errorf("couldn't uninstall %s: %s", id, out)
	}
	return err
}
