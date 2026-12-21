package android

import (
	"bufio"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mingo023/zoes-device/device"
)

func TestTheReadersAnswerIsADumpOfTheSizeItSays(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("xml 5\n<a/>\nxml 4\n<b/>"))
	for _, want := range []string{"<a/>\n", "<b/>"} {
		got, err := readDump(r)
		if err != nil || string(got) != want {
			t.Fatalf("got %q, %v, want %q", got, err, want)
		}
	}
}

// uiautomator writes an error and no dump for a screen that never holds still, which reads as a dump that isn't XML.
func TestAReaderWithNoDumpGivesWhatUiautomatorDoes(t *testing.T) {
	got, err := readDump(bufio.NewReader(strings.NewReader("none\n")))
	if err != nil || len(got) != 0 {
		t.Fatalf("got %q, %v", got, err)
	}
	_, none := flattenUI(got, device.Screen{Width: 1, Height: 1})
	_, old := flattenUI([]byte("ERROR: could not get idle state."), device.Screen{Width: 1, Height: 1})
	if none == nil || old == nil {
		t.Fatalf("got %v, want %v", none, old)
	}
}

func TestAReaderThatFailedIsAskedAgainAfterARest(t *testing.T) {
	var turn readerTurn
	now := time.Now()
	if !turn.asks(now) || turn.failed(now) || !turn.asks(now) {
		t.Fatal("one failure must leave the next read to the reader")
	}
	if !turn.failed(now) || turn.asks(now) || turn.asks(now.Add(readerRest-time.Second)) {
		t.Fatal("after two failures in a row the reader rests")
	}
	later := now.Add(readerRest)
	if !turn.asks(later) {
		t.Fatal("the reader is never asked again")
	}
	if !turn.failed(later) || turn.asks(later.Add(time.Second)) {
		t.Fatal("a reader that fails again rests again")
	}
	turn.answered()
	if !turn.asks(later) || turn.failed(later) {
		t.Fatal("an answer starts the count over")
	}
}

func TestTheReaderJarIsTheOneBuiltFromItsSource(t *testing.T) {
	pins, err := os.ReadFile("reader/reader.sha256")
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile("reader/Reader.java")
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{"Reader.java": source, "reader.jar": readerJar} {
		want := fmt.Sprintf("%x  %s\n", sha256.Sum256(body), name)
		if !strings.Contains(string(pins), want) {
			t.Errorf("%s isn't the one reader.sha256 names: run android/reader/build.sh and commit what it writes", name)
		}
	}
}

func TestAnAnswerTheReaderCouldNotHaveGivenIsAnError(t *testing.T) {
	for _, answer := range []string{"", "xml 9\n<a/>", "xml\n", "xml -1\n", "xml 0\n", "xml x\n", "ready\n", "fail no screen\n", "WARNING: linker\n"} {
		if got, err := readDump(bufio.NewReader(strings.NewReader(answer))); err == nil {
			t.Errorf("%q gave %q and no error", answer, got)
		}
	}
}

// uiautomator is the measure: the reader has to give the same elements on the home screen and on lists that don't
// change by themselves.
func TestTheReaderSeesWhatUiautomatorDumps(t *testing.T) {
	d := openDevice(t)
	s := d.(*session)
	ctx := context.Background()
	screens := [][]string{
		{"input", "keyevent", "3"},
		{"am", "start", "-W", "-a", "android.settings.SETTINGS"},
		{"am", "start", "-W", "-a", "android.settings.DISPLAY_SETTINGS"},
		{"am", "start", "-W", "-a", "android.settings.DATE_SETTINGS"},
	}
	// The last is read turned on its side, where the screen's size is another.
	t.Cleanup(func() { shell(t, d, "settings", "put", "system", "user_rotation", "0") })
	for i, open := range screens {
		if i == len(screens)-1 {
			shell(t, d, "settings", "put", "system", "accelerometer_rotation", "0")
			shell(t, d, "settings", "put", "system", "user_rotation", "1")
		}
		shell(t, d, open...)
		time.Sleep(3 * time.Second)
		began := time.Now()
		got, err := d.UI(ctx)
		if err != nil {
			t.Fatal(err)
		}
		took := time.Since(began)
		r := s.heldReader()
		if r == nil {
			t.Fatalf("%v: the reader isn't what read the screen", open)
		}
		// Android gives the screen to one at a time: uiautomator is asked once the reader has gone.
		s.dropReader(r)
		began = time.Now()
		dump, err := exec.Command("adb", "-s", d.Info().ID, "exec-out", "uiautomator", "dump", "/dev/stdout").Output()
		if err != nil {
			t.Fatal(err)
		}
		old := time.Since(began)
		want, err := flattenUI(dump, d.Screen())
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%v: the reader gave %d elements and uiautomator %d", open, len(got), len(want))
			for i := range min(len(got), len(want)) {
				if got[i] != want[i] {
					t.Errorf("element %d: the reader gave %+v, uiautomator %+v", i, got[i], want[i])
					break
				}
			}
		}
		t.Logf("%v on %+v: %d elements, the reader in %v, uiautomator in %v", open, d.Screen(), len(got), took.Round(time.Millisecond), old.Round(time.Millisecond))
	}
	shell(t, d, "input", "keyevent", "3")
}

func TestAReadAfterAnotherTakesNoSecondOfWatching(t *testing.T) {
	d := openDevice(t)
	ctx := context.Background()
	shell(t, d, "input", "keyevent", "3")
	time.Sleep(2 * time.Second)
	if _, err := d.UI(ctx); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	const reads = 5
	for range reads {
		if _, err := d.UI(ctx); err != nil {
			t.Fatal(err)
		}
	}
	each := time.Since(began) / reads
	t.Logf("a read of a still screen takes %v", each.Round(time.Millisecond))
	// uiautomator watches the screen for a second before each of its own.
	if each > 800*time.Millisecond {
		t.Errorf("a read took %v", each)
	}
}

func TestTheReaderLeavesTheScreenToOthersOnceNothingReads(t *testing.T) {
	d := openDevice(t)
	if _, err := d.UI(context.Background()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(readerLinger + 2*time.Second)
	if out := shell(t, d, "ps -A -o ARGS | grep dev.zoes.device.Reader | grep -v grep; true"); strings.TrimSpace(out) != "" {
		t.Fatalf("the reader is still there: %s", out)
	}
	// And the next read starts another.
	if els, err := d.UI(context.Background()); err != nil || len(els) == 0 {
		t.Fatalf("got %d elements, %v", len(els), err)
	}
}

func TestCloseTakesTheReaderOffTheDevice(t *testing.T) {
	d := openDevice(t)
	if _, err := d.UI(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	if out := shell(t, d, "ps -A -o ARGS | grep dev.zoes.device.Reader | grep -v grep; ls /data/local/tmp | grep zoes-reader; true"); strings.TrimSpace(out) != "" {
		t.Fatalf("left on the device: %s", out)
	}
}
