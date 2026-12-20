package ios

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mingo023/zoes-device/device"
)

func TestALogThatEndsStillTellsTheLinesItWroteLast(t *testing.T) {
	live, done := make(chan device.Line, 64), make(chan error, 1)
	// The first two are of the moment the log read back ended at, which it told already.
	for at := int64(9); at <= 60; at++ {
		live <- device.Line{At: at}
	}
	ended := errors.New("the simulator shut down")
	done <- ended
	var got []int64
	err := follow(context.Background(), 10, live, done, func(l device.Line) { got = append(got, l.At) })
	if err != ended {
		t.Fatal(err)
	}
	if len(got) != 50 || got[0] != 11 || got[49] != 60 {
		t.Fatalf("told %d of the 50 lines written before it ended: %v", len(got), got)
	}
}

const uncaught = `{"incident_id":"AB","bundleID":"dev.zoes.demo","bug_type":"309"}
{"captureTime":"2026-12-18 16:48:38.6921 +0000","procName":"Shop","procPath":"/Users/me/Library/Shop.app/Shop","coalitionName":"com.apple.CoreSimulator.SimDevice.82EC7C77-326D-4F72-BE65-BAA3F7C81A22",
 "exception":{"type":"EXC_BREAKPOINT","signal":"SIGTRAP"},"faultingThread":1,
 "threads":[{"frames":[]},{"frames":[{"imageOffset":10,"symbol":"_assertionFailure(_:)","imageIndex":1},{"imageOffset":20,"symbol":"Array.subscript.getter","imageIndex":1},{"imageOffset":30,"symbol":"Main.total(_:)","sourceFile":"main.swift","sourceLine":29,"imageIndex":0},{"imageOffset":255,"imageIndex":2}]}],
 "usedImages":[{"name":"Shop","path":"/Users/me/Library/Shop.app/Shop"},{"name":"libswiftCore.dylib","path":"/usr/lib/libswiftCore.dylib"},{"name":"UIKitCore","path":"/S/UIKitCore"}]}`

func TestASimulatorsCrashReportSaysWhyAndWhereInTheAppsOwnCode(t *testing.T) {
	r := parseReport([]byte(uncaught))
	if r.device != "82EC7C77-326D-4F72-BE65-BAA3F7C81A22" || r.App != "dev.zoes.demo" || r.ID != "AB" || r.At != time.Date(2026, 12, 18, 16, 48, 38, 692100000, time.UTC).UnixMilli() {
		t.Fatalf("%+v", r)
	}
	if r.Where != "Main.total(_:) (main.swift:29)" || r.What != "EXC_BREAKPOINT (SIGTRAP) in Array.subscript.getter" || r.Stack[3] != "0xff [UIKitCore]" {
		t.Errorf("%+v", r.Crash)
	}
	said := strings.Replace(uncaught, `"faultingThread":1`, `"faultingThread":1,"asi":{"libswiftCore.dylib":["Fatal error: Index out of range"]}`, 1)
	if r := parseReport([]byte(said)); r.What != "Fatal error: Index out of range" {
		t.Error(r.What)
	}
	for _, not := range []string{"", "{}\n{}", strings.Replace(uncaught, "com.apple.CoreSimulator.SimDevice.", "com.apple.Finder", 1), strings.Replace(uncaught, `"procPath":"/Users/me/Library/Shop.app/Shop"`, `"procPath":"/usr/bin/log"`, 1)} {
		if r := parseReport([]byte(not)); r.device != "" {
			t.Errorf("took %q", not)
		}
	}
}

func TestASimulatorsLogLineIsReadAndAnAppsNameCantBreakThePredicate(t *testing.T) {
	l, ok := parseLog([]byte(`{"messageType":"Error","timestamp":"2026-12-18 16:51:51.994036+0000","eventMessage":"No email","category":"Shop","processImagePath":"/x/Shop.app/Shop"}`), "")
	if !ok || l != (device.Line{At: 1797612711994, Level: "error", App: "Shop", Tag: "Shop", Text: "No email"}) {
		t.Fatalf("%+v", l)
	}
	if _, ok := parseLog([]byte("Filtering the log data using"), ""); ok {
		t.Error("took a line that isn't of the log")
	}
	if p := predicate(`My "App".app`); !strings.Contains(p, `"/My \"App\".app/"`) {
		t.Error(p)
	}
}
