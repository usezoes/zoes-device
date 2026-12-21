package live

import (
	"context"
	"errors"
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
