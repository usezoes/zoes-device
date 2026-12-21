package android

import (
	_ "embed"
	"os"
	"path/filepath"
	"runtime"
)

// serverJar is scrcpy's server, which runs on the device. It answers only a client of its own version, so it comes with
// this package rather than from whatever scrcpy the machine has.
//
//go:embed scrcpy/scrcpy-server
var serverJar []byte

// sdkRoots are where an Android SDK may be, the first to look in first.
func sdkRoots() []string {
	roots := []string{getenv("ANDROID_HOME"), getenv("ANDROID_SDK_ROOT")}
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "darwin":
		return append(roots, filepath.Join(home, "Library/Android/sdk"), "/opt/homebrew/share/android-commandlinetools", "/usr/local/share/android-commandlinetools")
	case "windows":
		local := getenv("LOCALAPPDATA")
		if local == "" {
			local = filepath.Join(home, "AppData", "Local")
		}
		return append(roots, filepath.Join(local, "Android", "Sdk"))
	}
	return append(roots, filepath.Join(home, "Android/Sdk"), "/opt/android-sdk", "/usr/lib/android-sdk")
}

// toolDirs are where adb is installed outside an SDK, for hosts launchd starts with a bare PATH.
var toolDirs = []string{"/opt/homebrew/bin", "/usr/local/bin"}

var sdkDirs = map[string]string{"adb": "platform-tools", "emulator": "emulator"}

// tool is name's path: on PATH, else in an Android SDK or toolDirs, else name itself so running it says it's missing.
func tool(name string) string {
	file := name
	if runtime.GOOS == "windows" {
		file += ".exe"
	}
	if p := onPath(file); p != "" {
		return p
	}
	var dirs []string
	for _, root := range sdkRoots() {
		if sub := sdkDirs[name]; root != "" && sub != "" {
			dirs = append(dirs, filepath.Join(root, sub))
		}
	}
	for _, d := range append(dirs, toolDirs...) {
		if p := filepath.Join(d, file); isExec(p) {
			return p
		}
	}
	return name
}

func isExec(p string) bool {
	fi, err := os.Stat(p)
	// Windows has no executable bit: the name says it.
	return err == nil && !fi.IsDir() && (runtime.GOOS == "windows" || fi.Mode()&0o111 != 0)
}

// installADB is a command that installs adb here, or "" where no one command does.
func installADB() string {
	switch runtime.GOOS {
	case "darwin":
		return "brew install --cask android-platform-tools"
	case "windows":
		return "winget install Google.PlatformTools"
	}
	for _, m := range []struct{ bin, command string }{
		{"pacman", "sudo pacman -S android-tools"},
		{"apt-get", "sudo apt-get install adb"},
		{"dnf", "sudo dnf install android-tools"},
	} {
		if onPath(m.bin) != "" {
			return m.command
		}
	}
	return ""
}
