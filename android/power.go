package android

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mingo023/zoes-device/device"
)

var _ device.Power = Backend{}

// avdBehind is the AVD id stands for, which is an adb serial while it runs.
func avdBehind(ctx context.Context, id string) (string, error) {
	if avd, ok := strings.CutPrefix(id, avdPrefix); ok {
		return avd, nil
	}
	if !strings.HasPrefix(id, "emulator-") {
		return "", device.ErrUnsupported
	}
	out, err := adbShell(ctx, id, "getprop ro.boot.qemu.avd_name")
	if err != nil {
		return "", err
	}
	if avd := strings.TrimSpace(string(out)); avd != "" {
		return avd, nil
	}
	return "", errors.New("this emulator doesn't say which virtual device it runs")
}

func (b Backend) Shutdown(ctx context.Context, id string) error {
	if strings.HasPrefix(id, avdPrefix) {
		return nil
	}
	avd, err := avdBehind(ctx, id)
	if err != nil {
		return err
	}
	return b.stop(ctx, id, avd)
}

func (b Backend) stop(ctx context.Context, serial, avd string) error {
	out, err := adb(ctx, "-s", serial, "emu", "kill")
	if err == nil && strings.HasPrefix(strings.TrimSpace(string(out)), "KO") {
		// Its console wants the password in the home it was started from. Android needs none.
		_, err = adbShell(ctx, serial, "reboot -p")
	}
	if err != nil {
		return err
	}
	launchMu.Lock()
	l := launches[avd]
	launchMu.Unlock()
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s is still closing", avdName(avd))
		case <-tick.C:
		}
		// It saves its state on the way out, and can't be started again before its process is gone.
		if out, err := adb(ctx, "devices", "-l"); err != nil || lists(string(out), serial) || locked(avd) {
			continue
		}
		if l == nil {
			return nil
		}
		select {
		case <-l.exited:
			return nil
		default:
		}
	}
}

func lists(out, serial string) bool {
	for _, d := range parseDevices(out) {
		if d.serial == serial {
			return true
		}
	}
	return false
}

// locked says whether an emulator has avd's files open. It leaves the lock behind when it is killed, so one whose
// process is gone doesn't count.
func locked(avd string) bool {
	dir := avdDir(avd)
	if dir == "" {
		return false
	}
	// A file with its process id, or a directory with that file where files can't be locked.
	lock := filepath.Join(dir, "hardware-qemu.ini.lock")
	pid, err := os.ReadFile(lock)
	if err != nil {
		pid, err = os.ReadFile(filepath.Join(lock, "pid"))
	}
	if err != nil {
		return false
	}
	return alive(strings.TrimSpace(strings.TrimRight(string(pid), "\x00")))
}

// erased are the files an AVD keeps its user's data in. The emulator makes them anew from the system image.
var erased = []string{"userdata-qemu.img*", "cache.img*", "sdcard.img.qcow2", "encryptionkey.img*", "snapshots"}

func (b Backend) Erase(ctx context.Context, id string) (string, error) {
	avd, err := avdBehind(ctx, id)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(id, avdPrefix) {
		if err := b.stop(ctx, id, avd); err != nil {
			return "", err
		}
	}
	dir := avdDir(avd)
	if dir == "" {
		return "", fmt.Errorf("%w: %s has no files here", device.ErrNotFound, avdName(avd))
	}
	// Held so that nothing starts it halfway.
	launchMu.Lock()
	defer launchMu.Unlock()
	if launches[avd] != nil || locked(avd) {
		return "", fmt.Errorf("%s is running", avdName(avd))
	}
	for _, pattern := range erased {
		files, _ := filepath.Glob(filepath.Join(dir, pattern))
		for _, f := range files {
			if err := os.RemoveAll(f); err != nil {
				return "", err
			}
		}
	}
	return avdPrefix + avd, nil
}
