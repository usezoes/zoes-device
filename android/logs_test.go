package android

import (
	"strings"
	"testing"

	"github.com/mingo023/zoes-device/device"
)

const crashed = `--------- beginning of crash
         1797612517.877  9138  9138 E AndroidRuntime: FATAL EXCEPTION: main
         1797612517.877  9138  9138 E AndroidRuntime: Process: dev.zoes.demo, PID: 9138
         1797612517.877  9138  9138 E AndroidRuntime: java.lang.RuntimeException: Unable to start activity
         1797612517.877  9138  9138 E AndroidRuntime: 	at android.app.ActivityThread.performLaunchActivity(ActivityThread.java:3449)
         1797612517.877  9138  9138 E AndroidRuntime: Caused by: java.lang.ArrayIndexOutOfBoundsException: length=0; index=0
         1797612517.877  9138  9138 E AndroidRuntime: 	at android.view.View.performClick(View.java:8083)
         1797612517.877  9138  9138 E AndroidRuntime: 	at dev.zoes.demo.Main.total(Main.java:21)
         1797612600.100  9900  9900 F DEBUG   : *** *** *** *** *** *** *** *** *** *** *** *** *** *** *** ***
         1797612600.100  9900  9900 F DEBUG   : pid: 9800, tid: 9800, name: zoes.game  >>> dev.zoes.game <<<
         1797612600.100  9900  9900 F DEBUG   : signal 6 (SIGABRT), code -1 (SI_QUEUE), fault addr --------
         1797612600.100  9900  9900 F DEBUG   : Abort message: 'no texture'
         1797612600.100  9900  9900 F DEBUG   :       #00 pc 000000000005b1c8  /apex/com.android.runtime/lib64/bionic/libc.so (abort+168)
         1797612600.100  9900  9900 F DEBUG   :       #01 pc 0000000000012a40  /data/app/~~x/dev.zoes.game-1/lib/x86_64/libgame.so (draw+52)
--------- beginning of system
         1797612700.500   678  9999 E ActivityManager: ANR in dev.zoes.demo (dev.zoes.demo/.Main)
         1797612700.500   678  9999 E ActivityManager: PID: 9200
         1797612700.500   678  9999 E ActivityManager: Reason: Input dispatching timed out
`

func TestACrashSaysWhyAndWhereInTheAppsOwnCode(t *testing.T) {
	got := parseCrashes(crashed)
	if len(got) != 3 {
		t.Fatalf("%+v", got)
	}
	for i, want := range []device.Crash{
		{At: 1797612700500, App: "dev.zoes.demo", Hang: true, What: "The app stopped answering: Input dispatching timed out"},
		{At: 1797612600100, App: "dev.zoes.game", What: "no texture", Where: "/data/app/~~x/dev.zoes.game-1/lib/x86_64/libgame.so (draw+52)"},
		{At: 1797612517877, App: "dev.zoes.demo", What: "java.lang.ArrayIndexOutOfBoundsException: length=0; index=0", Where: "dev.zoes.demo.Main.total(Main.java:21)"},
	} {
		c := got[i]
		if c.At != want.At || c.App != want.App || c.Hang != want.Hang || c.What != want.What || c.Where != want.Where {
			t.Errorf("crash %d: %+v", i, c)
		}
	}
	if again := parseCrashes(crashed); again[0].ID != got[0].ID || got[0].ID == got[2].ID {
		t.Error("a crash isn't told from the others, or from itself read again")
	}
}

func TestACrashPointsIntoTheCodeOfTheCauseItNames(t *testing.T) {
	head := "         1797612517.877  9138  9138 E AndroidRuntime: "
	wrapped := ""
	for _, text := range []string{
		"FATAL EXCEPTION: main",
		"Process: dev.zoes.demo, PID: 9138",
		"java.lang.IllegalStateException: Couldn't open the cart",
		"\tat dev.zoes.demo.Main.open(Main.java:40)",
		"\tat android.view.View.performClick(View.java:8083)",
		"Caused by: java.lang.ArithmeticException: divide by zero",
		"\tat dev.zoes.demo.Cart.total(Cart.java:12)",
		"\tat dev.zoes.demo.Main.open(Main.java:38)",
		"\t... 1 more",
	} {
		wrapped += head + text + "\n"
	}
	got := parseCrashes(wrapped)
	if len(got) != 1 || got[0].What != "java.lang.ArithmeticException: divide by zero" || got[0].Where != "dev.zoes.demo.Cart.total(Cart.java:12)" {
		t.Fatalf("%+v", got)
	}
	// A cause that is all the platform's leaves the app's own code where it was wrapped.
	for stack, want := range map[string]string{
		"dev.zoes.demo.Main.open(Main.java:40)|Caused by: java.io.IOException|java.io.File.read(File.java:1)":                                                              "dev.zoes.demo.Main.open(Main.java:40)",
		"com.shop.Main.open(Main.java:40)|Caused by: java.io.IOException|com.shop.Cart.total(Cart.java:12)":                                                                "com.shop.Cart.total(Cart.java:12)",
		"android.app.Activity.run(Activity.java:1)|Caused by: java.io.IOException":                                                                                         "",
		"dev.zoes.demo.Main.open(Main.java:40)|Caused by: java.io.FileNotFoundException: /data/user/0/dev.zoes.demo/files/cart.json|dev.zoes.demo.Cart.load(Cart.java:12)": "dev.zoes.demo.Cart.load(Cart.java:12)",
	} {
		if got := ownFrame(strings.Split(stack, "|"), "dev.zoes.demo"); got != want {
			t.Errorf("%s: %q", stack, got)
		}
	}
}

func TestALogLineKnowsItsAppEvenOnceItsProcessIsGone(t *testing.T) {
	names := parseProcesses("  PID NAME\n  678 system_server\n 9300 dev.zoes.demo:sync\n")
	var got []device.Line
	for _, line := range []string{
		`         1797612500.001   678   700 I ActivityManager: Start proc 9138:dev.zoes.demo/u0a123 for top-activity {dev.zoes.demo/dev.zoes.demo.Main}`,
		`         1797612501.250  9138  9138 W Shop    : No email given: try again`,
		`         1797612502.000  9300  9300 V Sync: `,
		`--------- beginning of main`,
		`         1797612503.000   999   999 I wpa_supplicant: wlan0: CTRL-EVENT`,
	} {
		if e, ok := parseEntry(line); ok {
			if l := names.read(e); isOf(l.App, "dev.zoes.demo") {
				got = append(got, l)
			}
		}
	}
	want := device.Line{At: 1797612501250, Level: "warn", App: "dev.zoes.demo", Tag: "Shop", Text: "No email given: try again"}
	if len(got) != 2 || got[0] != want || got[1].App != "dev.zoes.demo:sync" {
		t.Fatalf("%+v", got)
	}
}
