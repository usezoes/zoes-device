package ios

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/mingo023/zoes-device/device"
)

var _ device.Installer = (*session)(nil)

func (s *session) Installed(ctx context.Context) ([]device.App, error) {
	list, err := s.installed(ctx)
	if err != nil {
		return nil, err
	}
	// Without launchd's answer the apps still show, as if none ran.
	p, _ := s.processes(ctx)
	return usersApps(list, p), nil
}

func usersApps(list map[string]installedApp, p processes) []device.App {
	apps := []device.App{}
	for id, in := range list {
		if in.User {
			apps = append(apps, device.App{ID: id, Name: in.Name, Version: in.Version, PID: p.pidOf(frontEvent{bundle: id})})
		}
	}
	slices.SortFunc(apps, func(a, b device.App) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return apps
}

func (s *session) Install(ctx context.Context, path string) (string, error) {
	if filepath.Ext(filepath.Clean(path)) != ".app" {
		return "", fmt.Errorf("%w: a simulator takes a .app built for it", device.ErrUnsupported)
	}
	id, err := output(ctx, nil, "plutil", "-extract", "CFBundleIdentifier", "raw", "-o", "-", filepath.Join(path, "Info.plist"))
	if err != nil {
		return "", fmt.Errorf("%s isn't an app: it has no bundle id", filepath.Base(path))
	}
	return strings.TrimSpace(string(id)), s.simctl(ctx, "install", path)
}

var bundleRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]*$`)

func (s *session) onBundle(ctx context.Context, verb, id string) error {
	if !bundleRe.MatchString(id) {
		return device.ErrNotFound
	}
	return s.simctl(ctx, verb, id)
}

func (s *session) simctl(ctx context.Context, verb, arg string) error {
	_, err := output(ctx, nil, "xcrun", "simctl", verb, s.info.ID, arg)
	if err != nil {
		return fmt.Errorf("couldn't %s it: %s", verb, whyNot(err.Error()))
	}
	return nil
}

// whyNot is the reason in what simctl says, which comes after its own codes: "The request to open "a.b" failed." or
// an underlying error's line.
func whyNot(said string) string {
	why := said
	for _, line := range strings.Split(said, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "exit status") && !strings.HasPrefix(line, "Underlying error") && !strings.HasPrefix(line, "An error was encountered") {
			why = line
		}
	}
	return why
}

func (s *session) Launch(ctx context.Context, id string) error {
	err := s.onBundle(ctx, "launch", id)
	if err != nil && strings.Contains(err.Error(), "The request to open") {
		return fmt.Errorf("%s isn't installed, or couldn't start", id)
	}
	return err
}

func (s *session) Terminate(ctx context.Context, id string) error {
	err := s.onBundle(ctx, "terminate", id)
	if err != nil && strings.Contains(err.Error(), "found nothing to terminate") {
		return nil
	}
	return err
}

func (s *session) Uninstall(ctx context.Context, id string) error {
	return s.onBundle(ctx, "uninstall", id)
}
