package android

import (
	"bufio"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// readerJar is the screen reader that stays on the device, which reader/build.sh builds from reader/Reader.java.
//
//go:embed reader/reader.jar
var readerJar []byte

const (
	// readerLinger is how long the reader stays on the device after a read. While it stays, a read takes no process
	// to start and no second of watching the screen, and nothing else can read the screen through Android's
	// UiAutomation, as an instrumented test does: `uiautomator dump` took it for the two seconds of each read.
	readerLinger       = 10 * time.Second
	readerStartTimeout = 10 * time.Second
	// readerTries is how many times in a row the reader may fail before a session reads with uiautomator alone, and
	// readerRest how long it does before it asks the reader again: what kept the reader from the screen, as a test
	// that has UiAutomation, ends.
	readerTries = 2
	readerRest  = time.Minute
	// maxDump is more than any screen's dump takes.
	maxDump = 64 << 20
)

// reader is a Reader running on the device, asked on `adb shell`'s input and answering on its output.
type reader struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *os.File
	lines  *bufio.Reader
	exited chan struct{}
}

// startReader runs the jar at remote on the device and waits for it to have the screen.
func startReader(ctx context.Context, serial, remote string) (*reader, error) {
	script := "CLASSPATH=" + remote + " app_process / dev.zoes.device.Reader " + strconv.FormatInt(readerLinger.Milliseconds(), 10)
	cmd := command(context.Background(), "adb", "-s", serial, "shell", script)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	// A pipe of ours, which Wait leaves open: what the reader wrote before it ended is still read.
	out, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdout = w
	err = cmd.Start()
	w.Close()
	if err != nil {
		out.Close()
		return nil, err
	}
	r := &reader{cmd: cmd, in: in, out: out, lines: bufio.NewReaderSize(out, 1<<16), exited: make(chan struct{})}
	go func() {
		cmd.Wait()
		close(r.exited)
	}()

	ctx, cancel := context.WithTimeout(ctx, readerStartTimeout)
	defer cancel()
	defer context.AfterFunc(ctx, r.stop)()
	line, err := r.lines.ReadString('\n')
	if line = strings.TrimSpace(line); line != "ready" {
		r.stop()
		if line == "" && err != nil {
			line = err.Error()
		}
		return nil, fmt.Errorf("the screen reader didn't start: %s", strings.TrimPrefix(line, "fail "))
	}
	return r, nil
}

// dump asks for the screen. An error leaves the reader of no more use.
func (r *reader) dump(ctx context.Context) ([]byte, error) {
	defer context.AfterFunc(ctx, r.stop)()
	if _, err := io.WriteString(r.in, "dump\n"); err != nil {
		return nil, err
	}
	return readDump(r.lines)
}

// readDump reads one answer: "xml <bytes>" and that much of a dump, or "none" where uiautomator would have written an
// error in a dump's place, which is no dump at all.
func readDump(r *bufio.Reader) ([]byte, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	kind, size, _ := strings.Cut(strings.TrimSpace(line), " ")
	switch kind {
	case "none":
		return []byte{}, nil
	case "xml":
		n, err := strconv.Atoi(size)
		if err != nil || n <= 0 || n > maxDump {
			break
		}
		dump := make([]byte, n)
		_, err = io.ReadFull(r, dump)
		return dump, err
	}
	return nil, fmt.Errorf("the screen reader answered %q", strings.TrimSpace(line))
}

// stop ends the reader. The device ends its side when adb's goes.
func (r *reader) stop() {
	r.in.Close()
	r.cmd.Process.Kill()
	<-r.exited
	r.out.Close()
}

// dump is the screen as uiautomator writes it. It comes from the reader on the device, and from uiautomator itself
// where the reader doesn't run. The caller holds uiMu.
func (s *session) dump(ctx context.Context) ([]byte, error) {
	if s.readerTurn.asks(time.Now()) {
		out, err := s.read(ctx)
		if err == nil {
			s.readerTurn.answered()
			return out, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, errClosed) {
			return nil, err
		}
		if s.readerTurn.failed(time.Now()) {
			slog.Warn("android: the screen reader gave no screen, so uiautomator reads it for now", "device", s.info.ID, "again_in", readerRest, "err", err)
		}
	}
	return adb(ctx, "-s", s.info.ID, "exec-out", "uiautomator", "dump", "/dev/stdout")
}

// readerTurn is whether a session's next read is the reader's. After readerTries failures in a row it is
// uiautomator's for readerRest, then the reader gets one more try, and so on until it answers.
type readerTurn struct {
	fails int
	rests time.Time
}

func (t *readerTurn) asks(now time.Time) bool {
	return t.fails < readerTries || !now.Before(t.rests)
}

func (t *readerTurn) answered() { t.fails = 0 }

// failed counts a read the reader didn't answer, and says whether the reader rests now.
func (t *readerTurn) failed(now time.Time) bool {
	t.fails++
	if t.fails < readerTries {
		return false
	}
	t.rests = now.Add(readerRest)
	return true
}

// read asks the reader, starting it where it isn't there: it leaves by itself once nothing has read for a while.
func (s *session) read(ctx context.Context) ([]byte, error) {
	if r := s.heldReader(); r != nil {
		out, err := r.dump(ctx)
		if err == nil || ctx.Err() != nil {
			return out, err
		}
		s.dropReader(r)
	}
	if !s.readerThere {
		if err := s.push(ctx, readerJar, s.readerPath()); err != nil {
			return nil, err
		}
		s.readerThere = true
	}
	r, err := startReader(ctx, s.info.ID, s.readerPath())
	if err != nil {
		// A device started again has lost the jar.
		s.readerThere = false
		return nil, err
	}
	if !s.holdReader(r) {
		r.stop()
		return nil, errClosed
	}
	out, err := r.dump(ctx)
	if err != nil {
		s.dropReader(r)
	}
	return out, err
}

// readerPath is where the reader's jar goes on the device: beside the server's, under the session's own name.
func (s *session) readerPath() string {
	return strings.Replace(s.remote, "zoes-scrcpy-", "zoes-reader-", 1)
}

func (s *session) heldReader() *reader {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reader
}

// holdReader keeps r for the reads to come, unless the session closed meanwhile.
func (s *session) holdReader(r *reader) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.reader = r
	return true
}

func (s *session) dropReader(r *reader) {
	s.mu.Lock()
	if s.reader == r {
		s.reader = nil
	}
	s.mu.Unlock()
	r.stop()
}
