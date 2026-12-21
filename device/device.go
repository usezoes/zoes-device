// Package device is what every platform backend provides: a list of devices, and for one device a session that
// streams its screen as H.264 and takes input.
package device

import (
	"context"
	"errors"
	"time"
)

type Platform string

const (
	IOS     Platform = "ios"
	Android Platform = "android"
)

type Kind string

const (
	Simulator Kind = "simulator"
	Emulator  Kind = "emulator"
	Physical  Kind = "physical"
)

// Info describes a device a backend can open. ID is unique across backends: a simulator's UDID or an adb serial.
type Info struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Platform Platform `json:"platform"`
	Kind     Kind     `json:"kind"`
	OS       string   `json:"os"`
	Booted   bool     `json:"booted"`
}

// Screen is the device's display in pixels.
type Screen struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// StreamOptions are fixed for the life of a stream; a change of bitrate or scale opens a new one.
type StreamOptions struct {
	// Bitrate is the target average in bits per second.
	Bitrate int
	// Scale shrinks the picture before encoding, in (0, 1]; 1 is the screen's own size.
	Scale float64
	FPS   int
	// KeyInterval is the longest gap between key frames.
	KeyInterval time.Duration
}

// Frame is one H.264 access unit in Annex-B form. A key frame carries its SPS and PPS ahead of the IDR slice, so a
// decoder can start on any key frame.
type Frame struct {
	Data []byte
	Key  bool
	// At is when the backend received the frame.
	At time.Time
}

// Stream delivers frames until it is closed or fails; Frames is closed then, and Err says why.
type Stream interface {
	Frames() <-chan Frame
	Err() error
	Close() error
}

type Phase int

const (
	Down Phase = iota
	Move
	Up
)

// Touch is one finger's change. X and Y are fractions of the screen, 0 to 1 from the top left, so a client needs no
// knowledge of the device's size or of the stream's scale.
type Touch struct {
	Phase Phase   `json:"phase"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
}

type Button string

const (
	Home       Button = "home"
	Lock       Button = "lock"
	VolumeUp   Button = "volume_up"
	VolumeDown Button = "volume_down"
	// Back and AppSwitch exist on Android only.
	Back      Button = "back"
	AppSwitch Button = "app_switch"
)

// Element is one node of the screen's accessibility tree, flattened. Frame is in screen fractions like Touch.
type Element struct {
	Type    string `json:"type,omitempty"`
	Label   string `json:"label,omitempty"`
	ID      string `json:"id,omitempty"`
	Value   string `json:"value,omitempty"`
	Enabled bool   `json:"enabled"`
	// Secure is a field that hides what is typed in it, where the device says so.
	Secure bool `json:"secure,omitempty"`
	Frame  Rect `json:"frame"`
}

type Rect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// Session is one open device; its methods are safe to call from several goroutines. A session may run several
// streams at once, which is how a stream changes bitrate
// without a gap: the new one starts before the old one stops.
type Session interface {
	Info() Info
	Screen() Screen
	OpenStream(ctx context.Context, opts StreamOptions) (Stream, error)
	Touch(ctx context.Context, t Touch) error
	Press(ctx context.Context, b Button) error
	Type(ctx context.Context, text string) error
	// Screenshot is a PNG of the full screen.
	Screenshot(ctx context.Context) ([]byte, error)
	UI(ctx context.Context) ([]Element, error)
	Close() error
}

type Backend interface {
	Platform() Platform
	// Available is nil when the backend's tools are installed, else what is missing.
	Available(ctx context.Context) error
	List(ctx context.Context) ([]Info, error)
	Open(ctx context.Context, id string) (Session, error)
}

var (
	ErrNotFound    = errors.New("no such device")
	ErrNotBooted   = errors.New("the device isn't running")
	ErrUnsupported = errors.New("this device can't do that")
	ErrBusy        = errors.New("the device is being turned off or erased")
)
