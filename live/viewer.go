// Package live streams one device to one viewer, picking the bitrate and picture size the viewer's link can carry.
package live

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mingo023/zoes-device/device"
	"github.com/mingo023/zoes-device/internal/h264"
)

// Conn is the viewer's end: binary messages carry frames, text messages carry JSON both ways.
type Conn interface {
	WriteBinary(ctx context.Context, b []byte) error
	WriteText(ctx context.Context, b []byte) error
	// ReadText blocks for the viewer's next message.
	ReadText(ctx context.Context) ([]byte, error)
}

// Frame messages are [flags][seq uint32 BE][AVCC]; flags bit 0 marks a key frame.
const (
	flagKey    = 1
	headerSize = 5
)

const (
	tick       = 500 * time.Millisecond
	keyEvery   = 2 * time.Second
	queueCap   = 90
	switchStep = 0.15
	// maxLag is how far behind the viewer may fall before the server drops frames to catch up.
	maxLag = 600 * time.Millisecond
)

// ClientMessage is what a viewer sends.
type ClientMessage struct {
	Type string `json:"type"`
	// ack: the newest frame received and the decoder's queue.
	Seq     uint32 `json:"seq,omitempty"`
	Backlog int    `json:"backlog,omitempty"`
	// touch
	Phase string  `json:"phase,omitempty"`
	X     float64 `json:"x,omitempty"`
	Y     float64 `json:"y,omitempty"`
	// press
	Button string `json:"button,omitempty"`
	// type
	Text string `json:"text,omitempty"`
	// key: a DOM KeyboardEvent.code going down or up.
	Code string `json:"code,omitempty"`
	Down bool   `json:"down,omitempty"`
	// rotate
	Orientation string `json:"orientation,omitempty"`
	// size: the picture's long side in pixels as the viewer draws it.
	Long int `json:"long,omitempty"`
	// "keyframe" asks for a fresh key frame, after the viewer's decoder failed or fell behind. "pause" stops the
	// stream while the viewer can't be seen, and "resume" starts it again.
}

type configMessage struct {
	Type        string  `json:"type"`
	Codec       string  `json:"codec"`
	Description string  `json:"description"`
	Bitrate     int     `json:"bitrate"`
	Scale       float64 `json:"scale"`
}

type statsMessage struct {
	Type    string  `json:"type"`
	Bitrate int     `json:"bitrate"`
	Scale   float64 `json:"scale"`
	FPS     float64 `json:"fps"`
	DelayMS int64   `json:"delayMs"`
	Dropped int     `json:"dropped"`
}

type errorMessage struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

type sent struct {
	seq   uint32
	at    time.Time
	bytes int
}

type viewer struct {
	sess device.Session
	conn Conn
	ctl  *Controller
	lim  Limits
	log  *slog.Logger
	// onInput is told of each input before the device gets it; nil for none.
	onInput func()

	queue chan []byte
	// wantKey asks for a fresh stream, so a viewer resumes on a key frame.
	wantKey chan struct{}
	// pause carries true to stop streaming and false to start again.
	pause chan bool
	// recovering is set by a dropped frame until the viewer has caught up and a key frame was asked for; pump only.
	recovering bool
	// produced is what the current stream sent since the last tick, and overshoot how far that runs over what it
	// was asked for; pump only.
	produced  int
	overshoot float64
	// long is the screen's long side and drawn the picture's, as the viewer last said it draws it. The other two are
	// for the pump only.
	long                int
	drawn               atomic.Int64
	lastDrawn, sizedFor int

	mu       sync.Mutex
	inFlight []sent
	acked    int
	delay    time.Duration
	least    time.Duration
	backlog  int
	dropped  int
	frames   int
	seq      uint32
}

// Run streams sess to conn until ctx ends or the viewer goes away. onInput, when set, is called before each input the
// viewer sends reaches the device.
func Run(ctx context.Context, sess device.Session, conn Conn, lim Limits, onInput func(), log *slog.Logger) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s := sess.Screen()
	if lim.Pixels == 0 {
		lim.Pixels = s.Width * s.Height
	}
	v := &viewer{sess: sess, conn: conn, onInput: onInput, ctl: NewController(lim), lim: lim, log: log,
		queue: make(chan []byte, queueCap), wantKey: make(chan struct{}, 1), pause: make(chan bool, 1), overshoot: 1,
		long: max(s.Width, s.Height), lastDrawn: lim.Drawn, sizedFor: lim.Drawn}
	v.drawn.Store(int64(lim.Drawn))
	errs := make(chan error, 3)
	go func() { errs <- v.read(ctx) }()
	go func() { errs <- v.write(ctx) }()
	go func() { errs <- v.pump(ctx) }()
	err := <-errs
	cancel()
	return err
}

// options asks the encoder for less than the link carries by as much as it has been running over, and for a picture
// no larger than the viewer draws. A link that carries the ceiling isn't what limits the stream, so there an encoder
// running over is left alone: following it means a new stream every few seconds.
func (v *viewer) options(bitrate int) device.StreamOptions {
	ask := bitrate
	if bitrate < v.lim.Max {
		ask = int(float64(bitrate) / v.overshoot)
	}
	scale := min(Fit(ask, v.lim.Pixels, v.lim.FPS), Cap(v.sizedFor, v.long))
	return device.StreamOptions{Bitrate: ask, Scale: scale, FPS: v.lim.FPS, KeyInterval: keyEvery}
}

// resize sizes the next stream for how the viewer draws once that has stood for a tick, so a viewer being zoomed
// isn't sent a stream for each step. The first size counts at once: until it does the picture is the screen's own.
func (v *viewer) resize() {
	d := int(v.drawn.Load())
	if d == v.lastDrawn || v.sizedFor == 0 {
		v.sizedFor = d
	}
	v.lastDrawn = d
}

type opened struct {
	stream device.Stream
	opts   device.StreamOptions
	err    error
}

// pump moves frames from the device to the queue. A new bitrate or size opens a second stream, and the viewer moves
// to it on its first key frame, so a change never shows a gap. That stream opens and the old one closes off the pump:
// each takes up to a second, and the picture would stand still for it. While the viewer is paused no stream is open.
func (v *viewer) pump(ctx context.Context) error {
	var cur, next device.Stream
	var opts, nextOpts device.StreamOptions
	// wanted is a key frame asked for while a stream was opening, which that stream's first frame answers.
	var opening, wanted bool
	arrived := make(chan opened, 1)
	defer func() {
		for _, st := range []device.Stream{cur, next} {
			if st != nil {
				st.Close()
			}
		}
		if opening {
			go func() {
				if o := <-arrived; o.err == nil {
					o.stream.Close()
				}
			}()
		}
	}()
	var params *h264.Params
	var keyed, paused bool
	// A stream's first second carries its key frame and the encoder settling, so it says little about its rate.
	var since time.Time
	begin := func() error {
		opts = v.options(v.ctl.Bitrate())
		st, err := v.sess.OpenStream(ctx, opts)
		if err != nil {
			v.sendError(ctx, err)
			return err
		}
		cur, keyed, since, v.produced = st, false, time.Now(), 0
		return nil
	}
	if err := begin(); err != nil {
		return err
	}
	t := time.NewTicker(tick)
	defer t.Stop()
	start := func(o device.StreamOptions) {
		opening = true
		go func() {
			st, err := v.sess.OpenStream(ctx, o)
			arrived <- opened{st, o, err}
		}()
	}
	for {
		var curFrames, nextFrames <-chan device.Frame
		if cur != nil {
			curFrames = cur.Frames()
		}
		if next != nil {
			nextFrames = next.Frames()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case p := <-v.pause:
			if p == paused {
				continue
			}
			if paused = p; paused {
				for _, st := range []device.Stream{cur, next} {
					if st != nil {
						st.Close()
					}
				}
				cur, next = nil, nil
				continue
			}
			if err := begin(); err != nil {
				return err
			}
		case o := <-arrived:
			opening = false
			switch {
			case o.err != nil && cur == nil && !paused:
				v.sendError(ctx, o.err)
				return o.err
			case o.err != nil:
				v.log.Warn("couldn't open a stream", "bitrate", o.opts.Bitrate, "err", o.err)
				if wanted {
					select {
					case v.wantKey <- struct{}{}:
					default:
					}
				}
			case paused:
				go o.stream.Close()
			case cur == nil:
				cur, opts, keyed = o.stream, o.opts, false
				since, v.produced = time.Now(), 0
			default:
				next, nextOpts = o.stream, o.opts
			}
			wanted = false
		case <-t.C:
			if paused {
				continue
			}
			if time.Since(since) > time.Second {
				v.overshoot = Overshoot(v.overshoot, float64(v.produced*8)/tick.Seconds(), opts.Bitrate)
			}
			v.produced = 0
			s := v.sample()
			b := v.ctl.Update(time.Now(), s)
			v.resize()
			if next == nil && !opening && changed(opts, v.options(b)) {
				start(v.options(b))
			}
			v.sendStats(opts, s)
		case <-v.wantKey:
			switch {
			case opening:
				wanted = true
			case !paused && next == nil:
				start(v.options(v.ctl.Bitrate()))
			}
		case f, ok := <-nextFrames:
			if !ok {
				v.log.Warn("the new stream ended before its first key frame", "err", next.Err())
				next = nil
				continue
			}
			if !f.Key {
				continue
			}
			go cur.Close()
			cur, opts, next = next, nextOpts, nil
			keyed = false
			since, v.produced = time.Now(), 0
			if err := v.forward(ctx, f, opts, &params, &keyed); err != nil {
				return err
			}
		case f, ok := <-curFrames:
			if !ok {
				err := cur.Err()
				if err == nil {
					err = errors.New("the device stopped streaming")
				}
				if next != nil {
					cur, opts, next = next, nextOpts, nil
					keyed = false
					since, v.produced = time.Now(), 0
					continue
				}
				if opening {
					cur = nil
					continue
				}
				v.sendError(ctx, err)
				return err
			}
			v.produced += len(f.Data)
			if err := v.forward(ctx, f, opts, &params, &keyed); err != nil {
				return err
			}
		}
	}
}

func changed(a, b device.StreamOptions) bool {
	d := float64(b.Bitrate-a.Bitrate) / float64(a.Bitrate)
	return a.Scale != b.Scale || d > switchStep || d < -switchStep
}

// forward converts a frame and queues it. Until a stream's first key frame nothing is shown, and a full queue
// drops frames until the next key frame rather than letting the viewer fall further behind.
func (v *viewer) forward(ctx context.Context, f device.Frame, opts device.StreamOptions, params **h264.Params, keyed *bool) error {
	u := h264.Convert(f.Data)
	if !u.Key && !*keyed {
		// Once the link catches up after drops, ask for one key frame: Android's encoder may not make another for
		// many seconds. Asking per dropped frame instead turns every frame into a key frame on a slow link.
		if v.recovering && !v.lagging() {
			v.recovering = false
			select {
			case v.wantKey <- struct{}{}:
			default:
			}
		}
		return nil
	}
	if u.Key {
		if u.Params == nil {
			return nil
		}
		if !u.Params.Equal(*params) {
			*params = u.Params
			msg, _ := json.Marshal(configMessage{Type: "config", Codec: u.Params.Codec(),
				Description: base64.StdEncoding.EncodeToString(u.Params.Record()), Bitrate: opts.Bitrate, Scale: opts.Scale})
			// The config goes on the frame queue so it reaches the viewer just ahead of the key frame it belongs to.
			if !v.enqueue(append([]byte{0xff}, msg...)) {
				return nil
			}
		}
		*keyed = true
	}
	v.mu.Lock()
	v.seq++
	seq := v.seq
	v.mu.Unlock()
	b := make([]byte, headerSize, headerSize+len(u.AVCC))
	if u.Key {
		b[0] = flagKey
	}
	binary.BigEndian.PutUint32(b[1:], seq)
	b = append(b, u.AVCC...)
	if (!u.Key && v.lagging()) || !v.enqueue(b) {
		*keyed = false
		v.recovering = true
		v.mu.Lock()
		v.dropped++
		v.mu.Unlock()
	}
	return nil
}

// enqueue returns false when the queue is full.
func (v *viewer) enqueue(b []byte) bool {
	select {
	case v.queue <- b:
		return true
	default:
		return false
	}
}

// lagging is for the pump only, as the controller is.
func (v *viewer) lagging() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return len(v.inFlight) > 0 && time.Since(v.inFlight[0].at) > v.ctl.Trip()+maxLag
}

func (v *viewer) write(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case b := <-v.queue:
			if b[0] == 0xff {
				if err := v.conn.WriteText(ctx, b[1:]); err != nil {
					return err
				}
				continue
			}
			v.mu.Lock()
			v.inFlight = append(v.inFlight, sent{seq: binary.BigEndian.Uint32(b[1:]), at: time.Now(), bytes: len(b)})
			v.frames++
			v.mu.Unlock()
			if err := v.conn.WriteBinary(ctx, b); err != nil {
				return err
			}
		}
	}
}

// read takes the viewer's messages. Input goes to the device in order on its own, since some takes seconds, such as
// turning an Android device, and acks held behind it would read as a congested link.
func (v *viewer) read(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	inputs := make(chan ClientMessage, 256)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case m := <-inputs:
				if v.onInput != nil {
					v.onInput()
				}
				if err := Input(ctx, v.sess, m); err != nil && ctx.Err() == nil {
					v.sendError(ctx, err)
				}
			}
		}
	}()
	for {
		b, err := v.conn.ReadText(ctx)
		if err != nil {
			return err
		}
		var m ClientMessage
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		switch m.Type {
		case "ack":
			v.ack(m.Seq, m.Backlog)
		case "keyframe":
			select {
			case v.wantKey <- struct{}{}:
			default:
			}
		case "size":
			v.drawn.Store(int64(m.Long))
		case "pause", "resume":
			select {
			case <-v.pause:
			default:
			}
			v.pause <- m.Type == "pause"
		default:
			select {
			case inputs <- m:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
}

// ErrNotInput is Input's answer to a message that isn't input.
var ErrNotInput = errors.New("not an input message: touch, press, type, key or rotate")

// Input applies a touch, press, type, key or rotate message to sess.
func Input(ctx context.Context, sess device.Session, m ClientMessage) error {
	switch m.Type {
	case "touch":
		phase, ok := map[string]device.Phase{"down": device.Down, "move": device.Move, "up": device.Up}[m.Phase]
		if !ok {
			return errors.New("phase is down, move or up")
		}
		return sess.Touch(ctx, device.Touch{Phase: phase, X: clamp(m.X), Y: clamp(m.Y)})
	case "press":
		return sess.Press(ctx, device.Button(m.Button))
	case "type":
		return sess.Type(ctx, m.Text)
	case "key":
		kb, ok := sess.(device.Keyboard)
		if !ok {
			return device.ErrUnsupported
		}
		return kb.Key(ctx, device.Key{Code: m.Code, Down: m.Down})
	case "rotate":
		r, ok := sess.(device.Rotator)
		if !ok {
			return device.ErrUnsupported
		}
		return r.Rotate(ctx, device.Orientation(m.Orientation))
	}
	return ErrNotInput
}

func clamp(f float64) float64 { return min(1, max(0, f)) }

func (v *viewer) ack(seq uint32, backlog int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	now := time.Now()
	i := 0
	for ; i < len(v.inFlight) && v.inFlight[i].seq <= seq; i++ {
		v.acked += v.inFlight[i].bytes
		took := now.Sub(v.inFlight[i].at)
		v.delay = max(v.delay, took)
		if v.least == 0 || took < v.least {
			v.least = took
		}
	}
	v.inFlight = v.inFlight[i:]
	v.backlog = backlog
}

// sample takes the window since the last one. Frames still unacknowledged count by their age, so a link that went
// silent reads as congested without waiting for an ack.
func (v *viewer) sample() Sample {
	v.mu.Lock()
	defer v.mu.Unlock()
	s := Sample{Window: tick, AckedBytes: v.acked, Delay: v.delay, Least: v.least, Backlog: v.backlog, Dropped: v.dropped}
	if len(v.inFlight) > 0 {
		s.Delay = max(s.Delay, time.Since(v.inFlight[0].at))
	}
	s.SentBytes = s.AckedBytes
	for _, f := range v.inFlight {
		s.SentBytes += f.bytes
	}
	v.acked, v.delay, v.least, v.dropped = 0, 0, 0, 0
	return s
}

func (v *viewer) sendStats(opts device.StreamOptions, s Sample) {
	v.mu.Lock()
	fps := float64(v.frames) / tick.Seconds()
	v.frames = 0
	v.mu.Unlock()
	b, _ := json.Marshal(statsMessage{Type: "stats", Bitrate: opts.Bitrate, Scale: opts.Scale, FPS: fps, DelayMS: s.Delay.Milliseconds(), Dropped: s.Dropped})
	v.enqueue(append([]byte{0xff}, b...))
}

func (v *viewer) sendError(ctx context.Context, err error) {
	b, _ := json.Marshal(errorMessage{Type: "error", Message: err.Error()})
	v.conn.WriteText(ctx, b)
}
