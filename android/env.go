package android

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
)

var environ atomic.Pointer[func() []string]

// SetEnv has Android's tools found and run with the environment f gives, rather than this process's. A daemon started
// at login has neither ANDROID_HOME nor the PATH the user's shell sets.
func SetEnv(f func() []string) { environ.Store(&f) }

func env() []string {
	if f := environ.Load(); f != nil {
		return (*f)()
	}
	return os.Environ()
}

func getenv(name string) string {
	e := env()
	for _, kv := range slices.Backward(e) {
		k, v, ok := strings.Cut(kv, "=")
		if ok && (k == name || runtime.GOOS == "windows" && strings.EqualFold(k, name)) {
			return v
		}
	}
	return ""
}

// command runs one of Android's tools with their environment.
func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, tool(name), args...)
	cmd.Env = env()
	return cmd
}

// onPath is name's path on PATH, or "". A PATH entry that isn't absolute is passed over, as exec.LookPath does.
func onPath(file string) string {
	for _, dir := range filepath.SplitList(getenv("PATH")) {
		if p := filepath.Join(dir, file); filepath.IsAbs(dir) && isExec(p) {
			return p
		}
	}
	return ""
}
