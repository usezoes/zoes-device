package android

import "testing"

func TestTheAdbVersionIsThePlatformToolsRelease(t *testing.T) {
	out := "Android Debug Bridge version 1.0.41\nVersion 37.0.0-14910828\nInstalled as /x/adb\nRunning on Darwin 25.6.0 (arm64)\n"
	if got := parseAdbVersion(out); got != "37.0.0-14910828" {
		t.Fatalf("got %q", got)
	}
}

func TestTheAdbVersionFallsBackToTheProtocolsWhenThereIsNoRelease(t *testing.T) {
	if got := parseAdbVersion("Android Debug Bridge version 1.0.39\n"); got != "1.0.39" {
		t.Fatalf("got %q", got)
	}
	if got := parseAdbVersion("garbage"); got != "" {
		t.Fatalf("got %q", got)
	}
}
