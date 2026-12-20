package android

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mingo023/zoes-device/device"
)

var errClosed = errors.New("the session is closed")

const (
	serverStartTimeout  = 15 * time.Second
	serverGrace         = 300 * time.Millisecond
	serverExitTimeout   = 3 * time.Second
	controlWriteTimeout = 5 * time.Second
)

type session struct {
	info   device.Info
	remote string

	mu      sync.Mutex
	screen  device.Screen
	streams map[*stream]struct{}
	closed  bool

	controlMu sync.Mutex
	control   *server
	// lost is closed once the control server is gone, which an adb restart does to it while the device runs on.
	lost chan struct{}

	mods modifiers

	// uiMu has the screen read one at a time: Android ends a second uiautomator while one runs.
	uiMu sync.Mutex
	// reader is the screen reader on the device while it stays, which mu guards. readerThere is its jar having been
	// pushed, and readerFails how many times in a row it didn't answer, which uiMu guards.
	reader      *reader
	readerThere bool
	readerFails int
}

func openSession(ctx context.Context, info device.Info) (device.Session, error) {
	s := &session{
		info:    info,
		remote:  fmt.Sprintf("/data/local/tmp/zoes-scrcpy-%08x.jar", rand.Int32()),
		streams: map[*stream]struct{}{},
	}
	if err := s.refreshScreen(ctx); err != nil {
		return nil, err
	}
	if err := s.pushServer(ctx); err != nil {
		return nil, err
	}
	if err := s.startControl(ctx); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// startControl starts the server input goes through. The caller holds controlMu, or is alone with the session.
func (s *session) startControl(ctx context.Context) error {
	srv, err := s.startServer(ctx, serverOptions{control: true})
	if err != nil {
		return err
	}
	lost := make(chan struct{})
	go func() {
		io.Copy(io.Discard, srv.conn) // device messages we don't use must not back up
		close(lost)
	}()
	s.control, s.lost = srv, lost
	return nil
}

// pushServer puts scrcpy's server on the device.
func (s *session) pushServer(ctx context.Context) error {
	return s.push(ctx, serverJar, s.remote)
}

// push puts jar on the device at remote. adb pushes files only, so it passes through one.
func (s *session) push(ctx context.Context, jar []byte, remote string) error {
	f, err := os.CreateTemp("", "zoes-device-*.jar")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(jar)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	_, err = adb(ctx, "-s", s.info.ID, "push", f.Name(), remote)
	return err
}

func (s *session) Info() device.Info { return s.info }

func (s *session) Screen() device.Screen {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.screen
}

var rotationRe = regexp.MustCompile(`\brotation (\d)\b`)

// refreshScreen reads the display's current size: `wm size` (the override when set) turned by the display's rotation.
func (s *session) refreshScreen(ctx context.Context) error {
	out, err := adbShell(ctx, s.info.ID, "wm size; dumpsys display | grep mOverrideDisplayInfo; true")
	if err != nil {
		return err
	}
	screen, err := parseScreen(string(out))
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.screen = screen
	s.mu.Unlock()
	return nil
}

// parseScreen reads `wm size` output followed by the display's mOverrideDisplayInfo line.
func parseScreen(out string) (device.Screen, error) {
	var size string
	var rotation int
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "Physical size:"):
			if size == "" {
				size = strings.TrimSpace(strings.TrimPrefix(line, "Physical size:"))
			}
		case strings.HasPrefix(line, "Override size:"):
			size = strings.TrimSpace(strings.TrimPrefix(line, "Override size:"))
		case strings.Contains(line, "mOverrideDisplayInfo="):
			if m := rotationRe.FindStringSubmatch(line); m != nil {
				rotation, _ = strconv.Atoi(m[1])
			}
		}
	}
	w, h, ok := strings.Cut(size, "x")
	width, err1 := strconv.Atoi(w)
	height, err2 := strconv.Atoi(h)
	if !ok || err1 != nil || err2 != nil {
		return device.Screen{}, fmt.Errorf("can't read the screen size from %q", out)
	}
	if rotation%2 == 1 {
		width, height = height, width
	}
	return device.Screen{Width: width, Height: height}, nil
}

// follow turns the cached screen to the orientation of a video session, so touches keep landing after a rotation.
func (s *session) follow(width, height int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if (width > height) != (s.screen.Width > s.screen.Height) {
		s.screen.Width, s.screen.Height = s.screen.Height, s.screen.Width
	}
}

func (s *session) OpenStream(ctx context.Context, opts device.StreamOptions) (device.Stream, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, errClosed
	}
	screen := s.screen
	s.mu.Unlock()

	srv, err := s.startServer(ctx, serverOptions{stream: opts, maxSize: maxSize(screen, opts.Scale)})
	if err != nil {
		return nil, err
	}
	st := &stream{
		sess:     s,
		srv:      srv,
		frames:   make(chan device.Frame, 32),
		done:     make(chan struct{}),
		finished: make(chan struct{}),
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		srv.stop()
		return nil, errClosed
	}
	s.streams[st] = struct{}{}
	s.mu.Unlock()
	go st.run()
	return st, nil
}

func (s *session) send(ctx context.Context, msg []byte) error {
	s.controlMu.Lock()
	defer s.controlMu.Unlock()
	if s.control == nil {
		return errClosed
	}
	select {
	case <-s.lost:
		gone := s.control
		if err := s.startControl(ctx); err != nil {
			return err
		}
		go gone.stop()
	default:
	}
	deadline := time.Now().Add(controlWriteTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	s.control.conn.SetWriteDeadline(deadline)
	_, err := s.control.conn.Write(msg)
	return err
}

func (s *session) Touch(ctx context.Context, t device.Touch) error {
	return s.send(ctx, encodeTouch(t, s.Screen()))
}

func (s *session) Press(ctx context.Context, b device.Button) error {
	code, ok := keycodes[b]
	if !ok {
		return device.ErrUnsupported
	}
	return s.send(ctx, encodePress(code))
}

func (s *session) Type(ctx context.Context, text string) error {
	if text == "" {
		return nil
	}
	return s.send(ctx, encodeText(text))
}

func (s *session) Close() error {
	s.mu.Lock()
	s.closed = true
	streams := make([]*stream, 0, len(s.streams))
	for st := range s.streams {
		streams = append(streams, st)
	}
	reader := s.reader
	s.reader = nil
	s.mu.Unlock()
	for _, st := range streams {
		st.Close()
	}
	if reader != nil {
		reader.stop()
	}
	s.controlMu.Lock()
	if s.control != nil {
		s.control.stop()
		s.control = nil
	}
	s.controlMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), serverExitTimeout)
	defer cancel()
	_, err := adbShell(ctx, s.info.ID, "rm -f "+s.remote+" "+s.readerPath())
	return err
}

// server is one scrcpy server process on the device and our connection to it through an adb forward.
type server struct {
	serial string
	scid   int32
	port   string
	cmd    *exec.Cmd
	exited chan struct{}
	output *tail
	conn   net.Conn
}

func (s *session) startServer(ctx context.Context, o serverOptions) (*server, error) {
	o.scid = rand.Int32()
	srv := &server{serial: s.info.ID, scid: o.scid, exited: make(chan struct{}), output: &tail{}}

	out, err := adb(ctx, "-s", srv.serial, "forward", "tcp:0", fmt.Sprintf("localabstract:scrcpy_%08x", srv.scid))
	if err != nil {
		return nil, err
	}
	srv.port = strings.TrimSpace(string(out))

	script := "CLASSPATH=" + s.remote + " app_process / com.genymobile.scrcpy.Server " + strings.Join(serverArgs(o), " ")
	srv.cmd = command(context.Background(), "adb", "-s", srv.serial, "shell", script)
	srv.cmd.Stdout, srv.cmd.Stderr = srv.output, srv.output
	if err := srv.cmd.Start(); err != nil {
		srv.removeForward()
		return nil, err
	}
	go func() {
		srv.cmd.Wait()
		close(srv.exited)
	}()

	if srv.conn, err = srv.connect(ctx, !o.control); err != nil {
		srv.stop()
		return nil, err
	}
	return srv, nil
}

// connect dials the forward until the server is listening behind it: adb accepts connections whether or not it is, so
// the server's dummy byte is the proof.
func (srv *server) connect(ctx context.Context, video bool) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, serverStartTimeout)
	defer cancel()
	for {
		select {
		case <-srv.exited:
			return nil, fmt.Errorf("scrcpy server exited: %s", srv.output.String())
		case <-ctx.Done():
			return nil, fmt.Errorf("scrcpy server didn't start: %s", srv.output.String())
		case <-time.After(50 * time.Millisecond):
		}
		conn, err := net.DialTimeout("tcp", "127.0.0.1:"+srv.port, time.Second)
		if err != nil {
			continue
		}
		conn.SetReadDeadline(time.Now().Add(time.Second))
		var dummy [1]byte
		if _, err := io.ReadFull(conn, dummy[:]); err != nil {
			conn.Close()
			continue
		}
		conn.SetReadDeadline(time.Now().Add(serverStartTimeout))
		if err := readMeta(conn, video); err != nil {
			conn.Close()
			return nil, fmt.Errorf("%w: %s", err, srv.output.String())
		}
		conn.SetReadDeadline(time.Time{})
		return conn, nil
	}
}

// stop closes the connection, which ends the server on its next read or write; a server on a still screen has neither
// to do, so after a moment it is killed.
func (srv *server) stop() {
	if srv.conn != nil {
		srv.conn.Close()
	}
	select {
	case <-srv.exited:
	case <-time.After(serverGrace):
		ctx, cancel := context.WithTimeout(context.Background(), serverExitTimeout)
		adbShell(ctx, srv.serial, fmt.Sprintf("pkill -f scid=%08x", srv.scid))
		cancel()
		select {
		case <-srv.exited:
		case <-time.After(serverExitTimeout):
			srv.cmd.Process.Kill()
			<-srv.exited
		}
	}
	srv.removeForward()
}

func (srv *server) removeForward() {
	ctx, cancel := context.WithTimeout(context.Background(), serverExitTimeout)
	defer cancel()
	adb(ctx, "-s", srv.serial, "forward", "--remove", "tcp:"+srv.port)
}

// tail keeps the end of a server's output, for errors.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > 2048 {
		t.buf = t.buf[len(t.buf)-2048:]
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(bytes.TrimSpace(t.buf))
}
