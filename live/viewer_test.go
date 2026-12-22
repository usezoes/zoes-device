package live

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mingo023/zoes-device/device"
)

// turning is a device whose Rotate takes until release closes.
type turning struct {
	device.Session
	began, release chan struct{}
}

func (d turning) Rotate(ctx context.Context, _ device.Orientation) error {
	close(d.began)
	select {
	case <-d.release:
	case <-ctx.Done():
	}
	return nil
}

type script struct{ in chan string }

func (script) WriteBinary(context.Context, []byte) error { return nil }
func (script) WriteText(context.Context, []byte) error   { return nil }
func (s script) ReadText(ctx context.Context) ([]byte, error) {
	m, ok := <-s.in
	if !ok {
		return nil, errors.New("gone")
	}
	return []byte(m), nil
}

func TestAcksAreReadWhileTheDeviceIsStillTurning(t *testing.T) {
	d := turning{began: make(chan struct{}), release: make(chan struct{})}
	defer close(d.release)
	in := make(chan string, 2)
	v := &viewer{sess: d, conn: script{in}, inFlight: []sent{{seq: 1, at: time.Now(), bytes: 10}}}
	go v.read(t.Context())
	defer close(in)
	in <- `{"type":"rotate","orientation":"landscape_left"}`
	<-d.began
	in <- `{"type":"ack","seq":1}`
	for deadline := time.Now().Add(5 * time.Second); v.sample().AckedBytes == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the ack waits for the turn")
		}
	}
}

// fed is a stream the test sends frames down.
type fed struct {
	opts   device.StreamOptions
	frames chan device.Frame
}

func (f *fed) Frames() <-chan device.Frame { return f.frames }
func (*fed) Err() error                    { return nil }
func (*fed) Close() error                  { return nil }

// streaming is a device that hands each stream it opens to the test. With hold set, a stream after the first says it
// began opening and opens once hold closes, but for the one numbered refused, which fails then.
type streaming struct {
	device.Session
	opened      chan *fed
	began, hold chan struct{}
	opens       atomic.Int32
	refused     int32
}

func (*streaming) Screen() device.Screen { return device.Screen{Width: 1080, Height: 2400} }

func (d *streaming) OpenStream(ctx context.Context, opts device.StreamOptions) (device.Stream, error) {
	if n := d.opens.Add(1); n > 1 && d.hold != nil {
		d.began <- struct{}{}
		select {
		case <-d.hold:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if n == d.refused {
			return nil, errors.New("refused")
		}
	}
	f := &fed{opts: opts, frames: make(chan device.Frame, 4)}
	d.opened <- f
	return f, nil
}

// watched is a viewer that passes on each frame it is sent.
type watched struct {
	script
	frames chan []byte
}

func (w watched) WriteBinary(_ context.Context, b []byte) error {
	w.frames <- b
	return nil
}

var (
	keyFrame   = []byte{0, 0, 0, 1, 0x67, 0x64, 0x00, 0x28, 0xac, 0xd9, 0, 0, 1, 0x68, 0xeb, 0xe3, 0xcb, 0, 0, 1, 0x65, 0x88, 0x84, 0x00, 0x10}
	deltaFrame = []byte{0, 0, 0, 1, 0x41, 0x9a, 0x02}
	fast       = Limits{Min: 500_000, Start: 10_000_000, Max: 10_000_000, FPS: 60}
)

func within[T any](t *testing.T, c <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-c:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal(what)
		panic("unreachable")
	}
}

func TestFramesKeepComingWhileANewStreamOpens(t *testing.T) {
	d := &streaming{opened: make(chan *fed, 4), began: make(chan struct{}, 4), hold: make(chan struct{})}
	defer close(d.hold)
	in, frames := make(chan string, 4), make(chan []byte, 4)
	defer close(in)
	go Run(t.Context(), d, watched{script{in}, frames}, fast, nil, slog.New(slog.DiscardHandler))
	first := within(t, d.opened, "no stream was opened")
	first.frames <- device.Frame{Data: keyFrame, Key: true}
	within(t, frames, "the key frame didn't reach the viewer")
	in <- `{"type":"keyframe"}`
	within(t, d.began, "no new stream was asked for")
	first.frames <- device.Frame{Data: deltaFrame}
	within(t, frames, "a frame waits for the new stream to open")
}

func TestAStreamThatEndsWhileItsReplacementOpensGivesWayToIt(t *testing.T) {
	d := &streaming{opened: make(chan *fed, 4), began: make(chan struct{}, 4), hold: make(chan struct{})}
	in, frames := make(chan string, 4), make(chan []byte, 4)
	defer close(in)
	go Run(t.Context(), d, watched{script{in}, frames}, fast, nil, slog.New(slog.DiscardHandler))
	first := within(t, d.opened, "no stream was opened")
	in <- `{"type":"keyframe"}`
	within(t, d.began, "no new stream was asked for")
	close(first.frames)
	close(d.hold)
	second := within(t, d.opened, "the new stream didn't open")
	second.frames <- device.Frame{Data: keyFrame, Key: true}
	within(t, frames, "the viewer didn't move to the new stream")
}

func TestAKeyFrameAskedForWhileAStreamFailsToOpenIsAskedForAgain(t *testing.T) {
	d := &streaming{opened: make(chan *fed, 4), began: make(chan struct{}, 4), hold: make(chan struct{}), refused: 2}
	in := make(chan string, 4)
	defer close(in)
	go Run(t.Context(), d, script{in}, fast, nil, slog.New(slog.DiscardHandler))
	within(t, d.opened, "no stream was opened")
	in <- `{"type":"keyframe"}`
	within(t, d.began, "no new stream was asked for")
	in <- `{"type":"keyframe"}`
	// The second request is read before the stream it finds opening is let fail.
	time.Sleep(100 * time.Millisecond)
	close(d.hold)
	within(t, d.opened, "the key frame asked for meanwhile was forgotten")
}

func TestAViewerThatDrawsSmallGetsASmallPicture(t *testing.T) {
	d := &streaming{opened: make(chan *fed, 4)}
	in := make(chan string, 4)
	defer close(in)
	go Run(t.Context(), d, script{in}, fast, nil, slog.New(slog.DiscardHandler))
	if first := within(t, d.opened, "no stream was opened"); first.opts.Scale != 1 {
		t.Fatalf("a viewer that hasn't said how it draws got scale %v", first.opts.Scale)
	}
	in <- `{"type":"size","long":1200}`
	if second := within(t, d.opened, "no stream followed the size"); second.opts.Scale != 0.5 {
		t.Fatalf("1200 of 2400 pixels got scale %v", second.opts.Scale)
	}
}

func TestAnEncoderRunningOverIsLeftAloneOnALinkThatCarriesTheCeiling(t *testing.T) {
	v := &viewer{lim: Limits{Max: 10_000_000, Pixels: 1080 * 2400, FPS: 60}, overshoot: 2}
	if got := v.options(10_000_000).Bitrate; got != 10_000_000 {
		t.Fatalf("at the ceiling the encoder was asked for %d", got)
	}
	if got := v.options(4_000_000).Bitrate; got != 2_000_000 {
		t.Fatalf("below the ceiling the encoder was asked for %d, want half", got)
	}
}

func TestAViewerKnownToDrawSmallOpensOnASmallPicture(t *testing.T) {
	d := &streaming{opened: make(chan *fed, 4)}
	in := make(chan string)
	defer close(in)
	lim := fast
	lim.Drawn = 1200
	go Run(t.Context(), d, script{in}, lim, nil, slog.New(slog.DiscardHandler))
	if first := within(t, d.opened, "no stream was opened"); first.opts.Scale != 0.5 {
		t.Fatalf("1200 of 2400 pixels opened at scale %v", first.opts.Scale)
	}
}
