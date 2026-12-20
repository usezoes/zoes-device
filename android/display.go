package android

import (
	"cmp"
	"context"
	"encoding/binary"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// x11Dir is where a machine's X servers listen, each on the socket of its display's number.
var x11Dir = "/tmp/.X11-unix"

const magicCookie = "MIT-MAGIC-COOKIE-1"

// drawsWithCard is whether avd is set to draw with the graphics card, "Hardware" in Android Studio, rather than left
// for the emulator to choose.
func drawsWithCard(avd string) bool {
	config, err := os.ReadFile(filepath.Join(avdDir(avd), "config.ini"))
	return err == nil && iniValue(string(config), "hw.gpu.mode") == "host"
}

// sessionDisplay is the desktop session's display, as what the emulator needs in its environment to open it, for a
// process that has none of its own: a daemon started at login is running before there is one. It is nil unless the
// display answers, since the emulator hangs on one that doesn't.
func sessionDisplay(ctx context.Context) []string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	// A session gives its services the display once it is up.
	cmd := exec.CommandContext(ctx, "systemctl", "--user", "show-environment")
	cmd.Env = env()
	if getenv("XDG_RUNTIME_DIR") == "" {
		// A login shell's environment may lack what says where the session is.
		cmd.Env = append(cmd.Env, "XDG_RUNTIME_DIR="+filepath.Join("/run/user", strconv.Itoa(os.Getuid())))
	}
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	vars := map[string]string{}
	for line := range strings.Lines(string(out)) {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			vars[k] = v
		}
	}
	display := vars["DISPLAY"]
	number, ok := displayNumber(display)
	if !ok {
		return nil
	}
	home, _ := os.UserHomeDir()
	file, _ := os.ReadFile(cmp.Or(vars["XAUTHORITY"], filepath.Join(home, ".Xauthority")))
	host, _ := os.Hostname()
	if !displayAnswers(filepath.Join(x11Dir, "X"+number), xCookie(file, host, number)) {
		return nil
	}
	add := []string{"DISPLAY=" + display}
	if vars["XAUTHORITY"] != "" {
		add = append(add, "XAUTHORITY="+vars["XAUTHORITY"])
	}
	return add
}

// displayNumber is the number of a display on this machine, as the 1 of ":1" and ":1.0".
func displayNumber(display string) (string, bool) {
	number, ok := strings.CutPrefix(display, ":")
	number, _, _ = strings.Cut(number, ".")
	if !ok || number == "" || strings.Trim(number, "0123456789") != "" {
		return "", false
	}
	return number, true
}

// xCookie is the cookie an Xauthority file has for display number of this machine, or nil: one under host's name
// before one for any machine.
func xCookie(file []byte, host, number string) []byte {
	const local, wild = 256, 0xffff
	var any []byte
	for len(file) >= 2 {
		family := binary.BigEndian.Uint16(file)
		file = file[2:]
		// Address, number, name and data, each after its length.
		var field [4][]byte
		for i := range field {
			if len(file) < 2 || len(file)-2 < int(binary.BigEndian.Uint16(file)) {
				return any
			}
			n := int(binary.BigEndian.Uint16(file))
			field[i], file = file[2:2+n], file[2+n:]
		}
		if string(field[2]) != magicCookie || len(field[1]) != 0 && string(field[1]) != number {
			continue
		}
		if family == local && string(field[0]) == host {
			return field[3]
		}
		if family == wild && any == nil {
			any = field[3]
		}
	}
	return any
}

// displayAnswers is whether the X server on socket takes a client that shows cookie, or none.
func displayAnswers(socket string, cookie []byte) bool {
	conn, err := net.DialTimeout("unix", socket, time.Second)
	if err != nil {
		return false
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(2 * time.Second))
	name := ""
	if len(cookie) > 0 {
		name = magicCookie
	}
	// X's first words: byte order, protocol 11.0, then how the client proves itself, each padded to four bytes.
	hello := []byte{'l', 0, 11, 0, 0, 0}
	hello = binary.LittleEndian.AppendUint16(hello, uint16(len(name)))
	hello = binary.LittleEndian.AppendUint16(hello, uint16(len(cookie)))
	hello = append(hello, 0, 0)
	for _, part := range [][]byte{[]byte(name), cookie} {
		hello = append(hello, part...)
		hello = append(hello, make([]byte, (4-len(part)%4)%4)...)
	}
	if _, err := conn.Write(hello); err != nil {
		return false
	}
	var taken [1]byte
	_, err = conn.Read(taken[:])
	return err == nil && taken[0] == 1
}
