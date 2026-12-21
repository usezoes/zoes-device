package android

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"context"
)

// home makes an AVD home with one device, Pixel_9, and returns the device's directory.
func home(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ANDROID_AVD_HOME", dir)
	for _, env := range []string{"ANDROID_USER_HOME", "ANDROID_EMULATOR_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(env, t.TempDir())
	}
	t.Setenv("HOME", t.TempDir())
	at := filepath.Join(dir, "elsewhere")
	write(t, filepath.Join(dir, "Pixel_9.ini"), "path="+at+"\ntarget=android-36\n")
	write(t, filepath.Join(at, "config.ini"), "image.sysdir.1=system-images/android-36/google_apis/x86_64/\n")
	return at
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestErasingLeavesADeviceItsSettingsAndNoneOfItsData(t *testing.T) {
	fakeTools(t, "echo 'List of devices attached'", "")
	at := home(t)
	for _, f := range []string{"userdata-qemu.img", "userdata-qemu.img.qcow2", "cache.img", "encryptionkey.img.qcow2", "snapshots/default_boot/ram.bin"} {
		write(t, filepath.Join(at, f), "data")
	}
	id, err := Backend{}.Erase(context.Background(), "avd:Pixel_9")
	if err != nil || id != "avd:Pixel_9" {
		t.Fatal(id, err)
	}
	left, _ := os.ReadDir(at)
	if len(left) != 1 || left[0].Name() != "config.ini" {
		t.Fatalf("left %v", left)
	}
}

func TestADeviceAnEmulatorHasOpenIsNotErased(t *testing.T) {
	fakeTools(t, "echo 'List of devices attached'", "")
	at := home(t)
	write(t, filepath.Join(at, "userdata-qemu.img"), "data")
	lock := filepath.Join(at, "hardware-qemu.ini.lock")
	write(t, lock, strconv.Itoa(os.Getpid()))
	if _, err := (Backend{}).Erase(context.Background(), "avd:Pixel_9"); err == nil || !strings.Contains(err.Error(), "running") {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(at, "userdata-qemu.img")); err != nil {
		t.Fatal(err)
	}
	// One that was killed leaves its lock behind.
	write(t, lock, "999999999")
	if _, err := (Backend{}).Erase(context.Background(), "avd:Pixel_9"); err != nil {
		t.Fatal(err)
	}
}

func TestShuttingDownWaitsForTheEmulatorToGo(t *testing.T) {
	dir := t.TempDir()
	// adb lists the emulator twice more after it took the order.
	fakeTools(t, `cd "`+dir+`"
case "$*" in
*avd_name*) echo Pixel_9 ;;
*"emu kill"*) touch killed; echo OK ;;
*devices*) echo 'List of devices attached'
  if [ -e killed ] && [ "$(wc -l < asked 2>/dev/null || echo 0)" -ge 2 ]; then exit 0; fi
  [ -e killed ] && echo x >> asked
  echo 'emulator-5554 device' ;;
esac`, "")
	home(t)
	if err := (Backend{}).Shutdown(context.Background(), "emulator-5554"); err != nil {
		t.Fatal(err)
	}
	if asked, _ := os.ReadFile(filepath.Join(dir, "asked")); len(asked) != 4 {
		t.Fatalf("returned after %q", asked)
	}
}

func TestANewDeviceIsAPhoneOnTheNewestImageUnderANameOfItsOwn(t *testing.T) {
	home(t)
	sdk := t.TempDir()
	abi := map[string]string{"amd64": "x86_64", "arm64": "arm64-v8a"}
	for _, image := range []string{"android-35/google_apis", "android-36/google_apis_playstore", "android-37/android-wear"} {
		for _, a := range abi {
			write(t, filepath.Join(sdk, "system-images", image, a, "system.img"), "")
		}
	}
	have := images(sdk)
	if len(have) != 2 || have[0].api != 36 {
		t.Fatalf("%+v", have)
	}
	info, err := create(os.Getenv("ANDROID_AVD_HOME"), have[0])
	if err != nil || info.ID != "avd:Pixel_9_2" || info.Name != "Pixel 9 2" || info.OS != "16" {
		t.Fatalf("%+v, %v", info, err)
	}
	config, err := os.ReadFile(filepath.Join(avdDir("Pixel_9_2"), "config.ini"))
	lines := strings.Split(string(config), "\n")
	if err != nil || !slices.Contains(lines, "image.sysdir.1="+have[0].dir) || !slices.Contains(lines, "PlayStore.enabled=yes") {
		t.Fatalf("%s, %v", config, err)
	}
}
