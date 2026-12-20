package android

import (
	"reflect"
	"testing"

	"github.com/mingo023/zoes-device/device"
)

func TestInstalledAppsComeByNameWithThePidOfThoseThatRun(t *testing.T) {
	got := parseInstalled("package:dev.zoes.shop\npackage:com.acme.mail\npackage:bad;id\ndev.zoes.shop 4242\n")
	want := []device.App{{ID: "com.acme.mail", Name: "Mail"}, {ID: "dev.zoes.shop", Name: "Shop", PID: 4242}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	if got := parseInstalled("\n"); got == nil || len(got) != 0 {
		t.Fatalf("no apps is an empty list, got %+v", got)
	}
}

func TestTheAppJustInstalledIsTheOneUpdatedLast(t *testing.T) {
	out := "  Package [com.android.chrome] (a1):\n    lastUpdateTime=2026-12-19 10:00:00\n" +
		"  Package [dev.zoes.shop] (b2):\n    lastUpdateTime=2026-12-20 13:40:07\n" +
		"  Package [com.android.settings] (c3):\n    lastUpdateTime=2009-01-01 00:00:00\n"
	if got := parseLatest(out); got != "dev.zoes.shop" {
		t.Fatalf("got %q", got)
	}
}

func TestARefusedInstallSaysWhyInWords(t *testing.T) {
	for out, want := range map[string]string{
		"Performing Streamed Install\nadb: failed to install a.apk: Failure [INSTALL_FAILED_VERSION_DOWNGRADE: Downgrade detected]": "the one installed is newer; uninstall it first",
		"adb: failed to install a.apk: Failure [INSTALL_PARSE_FAILED_NOT_APK: Failed to parse a.apk]":                               "couldn't install it: Failed to parse a.apk",
		"Failure [INSTALL_FAILED_TEST_ONLY]": "couldn't install it: INSTALL_FAILED_TEST_ONLY",
		"adb: device offline\n":              "couldn't install it: adb: device offline",
	} {
		if got := whyNotInstalled(out); got != want {
			t.Errorf("%q: got %q, want %q", out, got, want)
		}
	}
}

func TestAnAppIdThatIsAScriptIsRefused(t *testing.T) {
	s := &session{}
	for _, id := range []string{"", "a;reboot", "$(reboot)", "a b"} {
		if err := s.Terminate(t.Context(), id); err != device.ErrNotFound {
			t.Errorf("%q: %v", id, err)
		}
	}
}
