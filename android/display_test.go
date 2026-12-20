package android

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// xauthority is an Xauthority file of entries (family, address, number, cookie).
func xauthority(entries ...[4]string) []byte {
	var file []byte
	for _, e := range entries {
		family := uint16(256)
		if e[0] == "wild" {
			family = 0xffff
		}
		file = binary.BigEndian.AppendUint16(file, family)
		for _, field := range []string{e[1], e[2], magicCookie, e[3]} {
			file = binary.BigEndian.AppendUint16(file, uint16(len(field)))
			file = append(file, field...)
		}
	}
	return file
}

func TestTheCookieIsTheOneForThisMachinesDisplay(t *testing.T) {
	file := xauthority([4]string{"", "other", "1", "theirs"}, [4]string{"wild", "", "1", "anyone's"}, [4]string{"", "here", "0", "another display's"}, [4]string{"", "here", "1", "ours"})
	for _, c := range []struct{ host, number, want string }{
		{"here", "1", "ours"},
		{"here", "0", "another display's"},
		{"elsewhere", "1", "anyone's"},
		{"here", "2", ""},
	} {
		if got := string(xCookie(file, c.host, c.number)); got != c.want {
			t.Errorf("%s:%s got %q, want %q", c.host, c.number, got, c.want)
		}
	}
	if got := xCookie(file[:len(file)-3], "here", "1"); string(got) != "anyone's" {
		t.Errorf("a file cut short gave %q", got)
	}
	if got := xCookie(nil, "here", "1"); got != nil {
		t.Errorf("no file gave %q", got)
	}
}

func TestOnlyADisplayOfThisMachineHasANumber(t *testing.T) {
	for display, want := range map[string]string{":0": "0", ":12.0": "12", "": "", "host:0": "", ":": "", ":x": "", "wayland-1": ""} {
		if got, ok := displayNumber(display); got != want || ok != (want != "") {
			t.Errorf("%q gave %q, %v", display, got, ok)
		}
	}
}

// xServer listens as display number's X server would, taking a client that shows cookie.
func xServer(t *testing.T, number, cookie string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "x11")
	if err != nil {
		t.Fatal(err)
	}
	old := x11Dir
	x11Dir = dir
	l, err := net.Listen("unix", filepath.Join(dir, "X"+number))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		l.Close()
		os.RemoveAll(dir)
		x11Dir = old
	})
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			head := make([]byte, 12)
			io.ReadFull(conn, head)
			name := make([]byte, (binary.LittleEndian.Uint16(head[6:])+3)&^3)
			data := make([]byte, (binary.LittleEndian.Uint16(head[8:])+3)&^3)
			io.ReadFull(conn, name)
			io.ReadFull(conn, data)
			shown := string(data[:binary.LittleEndian.Uint16(head[8:])])
			if bytes.Equal(head[:6], []byte{'l', 0, 11, 0, 0, 0}) && shown == cookie {
				conn.Write([]byte{1, 0, 11, 0, 0, 0, 0, 0})
			} else {
				conn.Write([]byte{0, 0, 11, 0, 0, 0, 0, 0})
			}
			conn.Close()
		}
	}()
}

func TestADisplayAnswersOnlyTheCookieItKnows(t *testing.T) {
	xServer(t, "7", "secret")
	socket := filepath.Join(x11Dir, "X7")
	if !displayAnswers(socket, []byte("secret")) {
		t.Error("the right cookie was refused")
	}
	if displayAnswers(socket, []byte("wrong")) || displayAnswers(socket, nil) {
		t.Error("a client without the cookie was taken")
	}
	if displayAnswers(filepath.Join(x11Dir, "X8"), []byte("secret")) {
		t.Error("a display nobody listens on answered")
	}
}

// startedWith boots avd with what stands in for the emulator and gives the flags and the DISPLAY it was started with.
func startedWith(t *testing.T, avd, gpuMode, systemctl string) (flags, display string) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("only Linux starts an emulator without a display")
	}
	said := filepath.Join(t.TempDir(), "said")
	fakeTools(t, "echo 'List of devices attached'", "echo \"$*\" > "+said+"\necho \"$DISPLAY\" >> "+said+"\nexit 1")
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "systemctl"), []byte("#!/bin/sh\n"+systemctl+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	home := t.TempDir()
	t.Setenv("ANDROID_AVD_HOME", home)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("DISPLAY", "")
	os.WriteFile(filepath.Join(home, avd+".ini"), []byte("path="+filepath.Join(home, avd+".avd")+"\n"), 0o644)
	os.Mkdir(filepath.Join(home, avd+".avd"), 0o755)
	os.WriteFile(filepath.Join(home, avd+".avd", "config.ini"), []byte("hw.gpu.enabled=yes\nhw.gpu.mode="+gpuMode+"\n"), 0o644)
	l, err := start(context.Background(), avd)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-l.exited:
	case <-time.After(10 * time.Second):
		t.Fatal("the emulator never ended")
	}
	out, err := os.ReadFile(said)
	if err != nil {
		t.Fatal(err)
	}
	flags, display, _ = strings.Cut(string(out), "\n")
	return flags, strings.TrimSpace(display)
}

func TestAnEmulatorSetToTheGraphicsCardGetsTheSessionsDisplay(t *testing.T) {
	xServer(t, "7", "")
	flags, display := startedWith(t, "Card", "host", "echo LANG=C; echo DISPLAY=:7; echo WAYLAND_DISPLAY=wayland-1")
	if strings.Contains(flags, "-gpu") || display != ":7" {
		t.Fatalf("started with %q on display %q", flags, display)
	}
}

func TestAnEmulatorLeftToChooseDrawsWithoutADisplayAsBefore(t *testing.T) {
	xServer(t, "7", "")
	flags, display := startedWith(t, "Auto", "auto", "echo DISPLAY=:7")
	if !strings.Contains(flags, "-gpu swiftshader_indirect") || display != "" {
		t.Fatalf("started with %q on display %q", flags, display)
	}
}

func TestAnEmulatorSetToTheGraphicsCardDrawsWithoutOneWhereNoDisplayAnswers(t *testing.T) {
	xServer(t, "7", "a cookie this machine has no file of")
	for name, systemctl := range map[string]string{
		"a display that refuses":    "echo DISPLAY=:7",
		"a display nobody has":      "echo DISPLAY=:8",
		"a session with none":       "echo LANG=C",
		"a machine with no session": "exit 1",
	} {
		flags, display := startedWith(t, "Card", "host", systemctl)
		if !strings.Contains(flags, "-gpu swiftshader_indirect") || display != "" {
			t.Errorf("%s: started with %q on display %q", name, flags, display)
		}
	}
}
