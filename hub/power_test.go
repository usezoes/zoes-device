package hub

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mingo023/zoes-device/device"
)

// poweredBackend has one device, which hold keeps from turning off until it is closed.
type poweredBackend struct {
	fakeBackend
	off    atomic.Bool
	erased atomic.Int32
	hold   chan struct{}
}

func (b *poweredBackend) List(context.Context) ([]device.Info, error) {
	return []device.Info{{ID: "A", Platform: device.IOS, Booted: !b.off.Load()}}, nil
}

func (b *poweredBackend) Shutdown(context.Context, string) error {
	<-b.hold
	b.off.Store(true)
	return nil
}

func (b *poweredBackend) Erase(ctx context.Context, id string) (string, error) {
	b.erased.Add(1)
	return "off:" + id, b.Shutdown(ctx, id)
}

func TestNothingOpensADeviceWhileItIsErased(t *testing.T) {
	b := &poweredBackend{hold: make(chan struct{})}
	h := New(b)
	var down atomic.Value
	h.OnDown = func(id string) { down.Store(id) }
	ctx := context.Background()
	if _, _, err := h.Acquire(ctx, "A"); err != nil {
		t.Fatal(err)
	}
	type reply struct {
		id  string
		err error
	}
	done := make(chan reply)
	asker, leave := context.WithCancel(ctx)
	go func() {
		id, err := h.Erase(asker, "A")
		done <- reply{id, err}
	}()
	for b.erased.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	// Whoever asked leaving doesn't stop it halfway.
	leave()
	if b.closed.Load() != 1 {
		t.Fatal("the session of a device being erased was left open")
	}
	if _, _, err := h.Acquire(ctx, "A"); !errors.Is(err, device.ErrBusy) {
		t.Fatalf("opened while being erased: %v", err)
	}
	if err := h.Shutdown(ctx, "A"); !errors.Is(err, device.ErrBusy) {
		t.Fatalf("turned off while being erased: %v", err)
	}
	close(b.hold)
	if got := <-done; got.err != nil || got.id != "off:A" || down.Load() != "A" {
		t.Fatalf("%+v, told of %v", got, down.Load())
	}
}

func TestAViewerComingBackDoesNotTurnADeviceOnAgain(t *testing.T) {
	b := &poweredBackend{hold: make(chan struct{})}
	close(b.hold)
	h := New(b)
	ctx := context.Background()
	_, leave, err := h.Running(ctx, "A")
	if err != nil {
		t.Fatal(err)
	}
	defer leave()
	if err := h.Shutdown(ctx, "A"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.Running(ctx, "A"); !errors.Is(err, device.ErrNotBooted) {
		t.Fatalf("got %v", err)
	}
	if b.opened.Load() != 1 {
		t.Fatalf("opened %d times", b.opened.Load())
	}
}

func TestADeviceWhoseBackendCantTurnItOffSaysSo(t *testing.T) {
	if err := New(&fakeBackend{}).Shutdown(context.Background(), "A"); !errors.Is(err, device.ErrUnsupported) {
		t.Fatal(err)
	}
}

// renamed is a device opened by one id that runs under another.
type renamed struct{ poweredBackend }

func (b *renamed) List(context.Context) ([]device.Info, error) {
	if b.opened.Load() == 0 {
		return []device.Info{{ID: "avd:A", Platform: device.IOS}}, nil
	}
	return []device.Info{{ID: "A", Platform: device.IOS, Booted: true}}, nil
}

func (b *renamed) Open(context.Context, string) (device.Session, error) {
	b.opened.Add(1)
	return &renamedSession{fakeSession{b: &b.fakeBackend}}, nil
}

type renamedSession struct{ fakeSession }

func (*renamedSession) Info() device.Info { return device.Info{ID: "A"} }

func TestTurningADeviceOffEndsTheSessionItWasStartedBy(t *testing.T) {
	b := &renamed{poweredBackend{hold: make(chan struct{})}}
	close(b.hold)
	h := New(b)
	if _, _, err := h.Acquire(context.Background(), "avd:A"); err != nil {
		t.Fatal(err)
	}
	if err := h.Shutdown(context.Background(), "A"); err != nil {
		t.Fatal(err)
	}
	if b.closed.Load() != 1 || len(h.open) != 0 {
		t.Fatalf("closed %d, %d left open", b.closed.Load(), len(h.open))
	}
}
