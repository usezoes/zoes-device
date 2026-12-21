package android

import (
	"context"
	"strings"
	"time"

	"github.com/mingo023/zoes-device/device"
)

var _ device.Checker = Backend{}

const toolTimeout = 3 * time.Second

func (Backend) Requirements(ctx context.Context) []device.Requirement {
	ctx, cancel := context.WithTimeout(ctx, toolTimeout)
	defer cancel()
	return []device.Requirement{
		{
			Name:    "adb",
			Why:     "Lists Android devices and emulators and talks to them",
			Found:   adbVersion(ctx),
			Install: installADB(),
		},
	}
}

func adbVersion(ctx context.Context) string {
	out, err := command(ctx, "adb", "version").Output()
	if err != nil {
		return ""
	}
	return parseAdbVersion(string(out))
}

// parseAdbVersion prefers the platform-tools release ("Version 37.0.0-…") to the protocol's ("version 1.0.41").
func parseAdbVersion(out string) string {
	lines := strings.Split(out, "\n")
	for _, line := range lines {
		if v, ok := strings.CutPrefix(line, "Version "); ok {
			return strings.TrimSpace(v)
		}
	}
	if len(lines) > 0 {
		if _, v, ok := strings.Cut(lines[0], "version "); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
