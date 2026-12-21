package android

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeTools puts shell scripts in the place of adb and the emulator.
func fakeTools(t *testing.T, adb, emulator string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell")
	}
	dir := t.TempDir()
	for name, script := range map[string]string{"adb": adb, "emulator": emulator} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestAnEmulatorThatStopsWhileStartingIsSaidAtOnceWithItsReason(t *testing.T) {
	fakeTools(t, "echo 'List of devices attached'", "echo 'INFO    | Android emulator version 36'\necho 'ERROR   | x86_64 emulation currently requires hardware acceleration!'\nexit 1")
	began := time.Now()
	_, err := Backend{}.Open(context.Background(), "avd:Pixel_9")
	if err == nil || !strings.Contains(err.Error(), "Pixel 9 didn't start: x86_64 emulation currently requires hardware acceleration!") {
		t.Fatalf("got %v", err)
	}
	if took := time.Since(began); took > 10*time.Second {
		t.Fatalf("took %v", took)
	}
	if len(launches) != 0 {
		t.Fatal("the emulator that stopped is still held as running")
	}
}

func TestAnEmulatorRefusesOnlyWhenItCameUpSinceTheLaunch(t *testing.T) {
	l := &launch{before: parseDevices("emulator-5554 unauthorized transport_id:1\n")}
	if l.refused(parseDevices("emulator-5554 unauthorized transport_id:1\n0123 unauthorized usb:1\nemulator-5556 offline transport_id:3\n")) {
		t.Error("another device's refusal was taken for this one's")
	}
	if !l.refused(parseDevices("emulator-5554 unauthorized transport_id:1\nemulator-5556 unauthorized transport_id:3\n")) {
		t.Error("the new emulator's refusal was missed")
	}
}
