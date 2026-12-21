package android

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/mingo023/zoes-device/device"
)

func TestDevicesAreReadFromTheListing(t *testing.T) {
	out := `List of devices attached
emulator-5554          device product:sdk_gphone64_arm64 model:sdk_gphone64_arm64 device:emu64a transport_id:2
R5CT1234ABC            device usb:1-1 product:beyond1 model:SM_G973F device:beyond1 transport_id:3
0123456789             unauthorized usb:1-2 transport_id:4
* daemon started successfully

`
	devs := parseDevices(out)
	if len(devs) != 3 {
		t.Fatalf("got %+v", devs)
	}
	if devs[0].serial != "emulator-5554" || devs[0].state != "device" || devs[0].name() != "sdk gphone64 arm64" {
		t.Errorf("emulator: %+v", devs[0])
	}
	if devs[1].name() != "SM G973F" {
		t.Errorf("phone: %+v", devs[1])
	}
	if devs[2].state != "unauthorized" || devs[2].name() != "0123456789" {
		t.Errorf("unauthorized: %+v", devs[2])
	}
}

func TestTheScreenIsTheOverrideWhenThereIsOne(t *testing.T) {
	got, err := parseScreen("Physical size: 1080x2424\nOverride size: 720x1616\n")
	if err != nil || got != (device.Screen{Width: 720, Height: 1616}) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestTheScreenTurnsWithTheDisplayRotation(t *testing.T) {
	out := "Physical size: 1080x2424\n    mOverrideDisplayInfo=DisplayInfo{\"Built-in Screen\", real 2424 x 1080, rotation 1, state ON, installOrientation ROTATION_0}\n"
	got, err := parseScreen(out)
	if err != nil || got != (device.Screen{Width: 2424, Height: 1080}) {
		t.Fatalf("got %+v, %v", got, err)
	}
	upright := "Physical size: 1080x2424\n    mOverrideDisplayInfo=DisplayInfo{real 1080 x 2424, rotation 0, state ON}\n"
	if got, _ := parseScreen(upright); got != (device.Screen{Width: 1080, Height: 2424}) {
		t.Fatalf("upright: %+v", got)
	}
}

func TestAScreenWithNoSizeIsAnError(t *testing.T) {
	if _, err := parseScreen("error: closed"); err == nil {
		t.Fatal("no error")
	}
}

func TestFollowingAVideoSessionTurnsTheScreen(t *testing.T) {
	s := &session{screen: device.Screen{Width: 1080, Height: 2424}}
	s.follow(1212, 540)
	if got := s.Screen(); got != (device.Screen{Width: 2424, Height: 1080}) {
		t.Fatalf("landscape: %+v", got)
	}
	s.follow(1000, 400)
	if got := s.Screen(); got != (device.Screen{Width: 2424, Height: 1080}) {
		t.Fatalf("still landscape: %+v", got)
	}
	s.follow(540, 1212)
	if got := s.Screen(); got != (device.Screen{Width: 1080, Height: 2424}) {
		t.Fatalf("portrait: %+v", got)
	}
}

func TestToolsOffAPathAreFoundWhereTheyreInstalled(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "scrcpy"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "")
	defer func(d []string) { toolDirs = d }(toolDirs)
	toolDirs = []string{dir}
	if got := tool("scrcpy"); got != filepath.Join(dir, "scrcpy") {
		t.Fatalf("tool = %q", got)
	}
}

func TestAToolInTheSDKIsFoundWhereTheEnvironmentSaysTheSDKIs(t *testing.T) {
	sdk := t.TempDir()
	name := "emulator"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	at := filepath.Join(sdk, "emulator", name)
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "")
	t.Setenv("ANDROID_HOME", filepath.Join(sdk, "gone"))
	t.Setenv("ANDROID_SDK_ROOT", sdk)
	if got := tool("emulator"); got != at {
		t.Fatalf("tool = %q, want %q", got, at)
	}
}

func TestToolsFollowTheEnvironmentTheHostGives(t *testing.T) {
	sdk := t.TempDir()
	name := "adb"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	at := filepath.Join(sdk, "platform-tools", name)
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { environ.Store(nil) })
	SetEnv(func() []string { return []string{"ANDROID_HOME=/gone", "ANDROID_HOME=" + sdk} })
	if got := tool("adb"); got != at {
		t.Fatalf("in the SDK: %q, want %q", got, at)
	}
	SetEnv(func() []string { return []string{"PATH=" + filepath.Dir(at)} })
	if got := tool("adb"); got != at {
		t.Fatalf("on PATH: %q, want %q", got, at)
	}
	if err := (Backend{}).Available(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestTheServerInThisPackageIsTheOneItSpeaksTo(t *testing.T) {
	// The jar's own version isn't readable without Android's tools, so its hash is pinned to the release's.
	if got := fmt.Sprintf("%x", sha256.Sum256(serverJar)); serverVersion != "5.1" || got != "7adb82c9634e015df3b34d7eef44a2a0fde4cd2a5d302a886e438e47f15c1739" {
		t.Fatalf("server %s has hash %s; update both together", serverVersion, got)
	}
}

func TestAVDsAreReadWithoutTheEmulatorsLogLines(t *testing.T) {
	out := "INFO    | Storing crashdata in: /tmp/x\nPixel_8_API_36\nZoes_Pixel_9\n\n"
	got := parseAVDs(out)
	if len(got) != 2 || got[0] != "Pixel_8_API_36" || got[1] != "Zoes_Pixel_9" {
		t.Fatalf("got %q", got)
	}
}

func TestAnAVDsVersionComesFromItsSystemImage(t *testing.T) {
	if got := androidVersion("image.sysdir.1=system-images/android-36/google_apis_playstore/arm64-v8a/\n"); got != "16" {
		t.Errorf("36: %q", got)
	}
	if got := androidVersion("image.sysdir.1 = system-images/android-30/default/x86/\n"); got != "API 30" {
		t.Errorf("30: %q", got)
	}
	if got := androidVersion("hw.lcd.width=1080\n"); got != "" {
		t.Errorf("none: %q", got)
	}
}
