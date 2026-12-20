package tools

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mingo023/zoes-device/device"
)

// journal is a log already written.
type journal []device.Line

func (j journal) Logs(_ context.Context, q device.LogAsk, on func(device.Line)) error {
	for _, l := range j {
		if q.App == "" || l.App == q.App {
			on(l)
		}
	}
	return nil
}
func (j journal) Crashes(context.Context) ([]device.Crash, error) { return nil, nil }

func read(t *testing.T, j journal, a logArgs) string {
	t.Helper()
	out, err := readLog(t.Context(), j, a)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestALogIsItsLastLinesAndSaysHowManyCameBefore(t *testing.T) {
	var j journal
	for _, text := range []string{"one", "two", "three"} {
		j = append(j, device.Line{App: "shop", Level: "info", Tag: "Cart", Text: text})
	}
	j = append(j, device.Line{App: "other", Level: "error", Text: "noise"})
	got := read(t, j, logArgs{App: "shop", Limit: 2})
	if !strings.HasPrefix(got, "shop's log, last 5 min, 1 earlier lines left out:\n") || strings.Contains(got, "one") || strings.Contains(got, "noise") || !strings.HasSuffix(got, "info Cart: three") {
		t.Fatal(got)
	}
	if got := read(t, j, logArgs{App: "*", Level: "warn"}); !strings.HasSuffix(got, "error other: noise") || strings.Contains(got, "three") {
		t.Fatal(got)
	}
	if got := read(t, j, logArgs{App: "shop", Contains: "CART"}); !strings.Contains(got, "one") {
		t.Fatal(got)
	}
	if got := read(t, j, logArgs{App: "shop", Contains: "pear", Limit: -1, Minutes: -3}); got != "shop's log, last 5 min: nothing that matches." {
		t.Fatal(got)
	}
}

func TestCrashesShowTheStackOfTheNewestOnly(t *testing.T) {
	at := time.Now().UnixMilli()
	all := []device.Crash{
		{At: at, App: "shop", What: "divide by zero", Where: "Cart.total", Stack: []string{"Cart.total", "Main.open"}},
		{At: at - 1, App: "shop", What: "no such file", Stack: []string{"File.read"}},
		{At: at - 2, App: "game", What: "no texture"},
	}
	got := tellCrashes(all, "shop")
	if !strings.Contains(got, "divide by zero\n  in Cart.total\n    Cart.total\n    Main.open\n") || !strings.Contains(got, "no such file") || strings.Contains(got, "File.read") || strings.Contains(got, "texture") {
		t.Fatal(got)
	}
	if got := tellCrashes(all, "mail"); got != "No crash." {
		t.Fatal(got)
	}
}
