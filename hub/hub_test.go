package hub

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mingo023/zoes-device/device"
)

type fakeBackend struct{ opened, closed atomic.Int32 }

func (b *fakeBackend) Platform() device.Platform       { return device.IOS }
func (b *fakeBackend) Available(context.Context) error { return nil }
func (b *fakeBackend) List(context.Context) ([]device.Info, error) {
	return []device.Info{{ID: "A", Platform: device.IOS, Booted: true}}, nil
}
func (b *fakeBackend) Open(context.Context, string) (device.Session, error) {
	b.opened.Add(1)
	return &fakeSession{b: b}, nil
}

type fakeSession struct {
	device.Session
	b *fakeBackend
}

func (s *fakeSession) Close() error { s.b.closed.Add(1); return nil }

func TestTwoUsersShareOneSessionThatClosesAfterTheLastLeaves(t *testing.T) {
	b := &fakeBackend{}
	h := New(b)
	h.linger = 20 * time.Millisecond
	ctx := context.Background()
	s1, r1, err := h.Acquire(ctx, "A")
	if err != nil {
		t.Fatal(err)
	}
	s2, r2, _ := h.Acquire(ctx, "A")
	if s1 != s2 || b.opened.Load() != 1 {
		t.Fatalf("opened %d sessions", b.opened.Load())
	}
	r1()
	r1()
	time.Sleep(50 * time.Millisecond)
	if b.closed.Load() != 0 {
		t.Fatal("closed while a user remained")
	}
	r2()
	time.Sleep(50 * time.Millisecond)
	if b.closed.Load() != 1 {
		t.Fatal("not closed after the last user left")
	}
}

func TestReturningWithinTheLingerReusesTheSession(t *testing.T) {
	b := &fakeBackend{}
	h := New(b)
	h.linger = 200 * time.Millisecond
	_, r, _ := h.Acquire(context.Background(), "A")
	r()
	_, r, _ = h.Acquire(context.Background(), "A")
	defer r()
	if b.opened.Load() != 1 || b.closed.Load() != 0 {
		t.Fatalf("opened %d, closed %d", b.opened.Load(), b.closed.Load())
	}
}

func TestAnUnknownDeviceFails(t *testing.T) {
	if _, _, err := New(&fakeBackend{}).Acquire(context.Background(), "nope"); err != device.ErrNotFound {
		t.Fatalf("got %v", err)
	}
}

type stuckBackend struct{ fakeBackend }

func (b *stuckBackend) Platform() device.Platform { return device.Android }
func (b *stuckBackend) List(ctx context.Context) ([]device.Info, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestAStuckBackendDoesNotHideTheOthersDevices(t *testing.T) {
	h := New(&fakeBackend{}, &stuckBackend{})
	h.listWait = 20 * time.Millisecond
	list, problems := h.List(context.Background())
	if len(list) != 1 || list[0].ID != "A" {
		t.Fatalf("list %v, want A", list)
	}
	if len(problems) != 1 || problems[0].Platform != device.Android {
		t.Fatalf("problems %v, want one for android", problems)
	}
}

// slowBackend lists at once the first time and never after.
type slowBackend struct {
	fakeBackend
	lists atomic.Int32
}

func (b *slowBackend) List(ctx context.Context) ([]device.Info, error) {
	if b.lists.Add(1) == 1 {
		return b.fakeBackend.List(ctx)
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestABackendThatTurnsSlowKeepsTheDevicesItListed(t *testing.T) {
	h := New(&slowBackend{})
	h.listWait = 20 * time.Millisecond
	h.List(context.Background())
	if list, problems := h.List(context.Background()); len(list) != 1 || list[0].ID != "A" || len(problems) != 1 {
		t.Fatalf("%v %v", list, problems)
	}
}
