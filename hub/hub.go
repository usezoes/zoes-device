// Package hub lists devices across backends and shares one open session per device among its users.
package hub

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/mingo023/zoes-device/device"
)

// linger keeps a session open after its last user leaves, so a reload or a quick reopen doesn't restart the
// device's tools.
const linger = 30 * time.Second

// listWait bounds each backend's listing, so a wedged emulator, whose adb calls never return, doesn't hide every
// other device.
const listWait = 5 * time.Second

type Hub struct {
	backends []device.Backend
	linger   time.Duration
	listWait time.Duration

	// OnDown, when set, is called with the id of a device that was turned off or erased. Set before use.
	OnDown func(id string)

	mu   sync.Mutex
	open map[string]*entry
	// busy is the devices being turned off or erased, which nothing may open until that is over.
	busy map[string]bool
	// last is what each backend listed when it last could.
	last map[device.Platform][]device.Info
}

type entry struct {
	ready chan struct{}
	sess  device.Session
	err   error
	users int
	timer *time.Timer
}

func New(backends ...device.Backend) *Hub {
	return &Hub{backends: backends, linger: linger, listWait: listWait, open: map[string]*entry{}, busy: map[string]bool{}, last: map[device.Platform][]device.Info{}}
}

// Problem is a backend that can't run here, and why.
type Problem struct {
	Platform device.Platform `json:"platform"`
	Message  string          `json:"message"`
}

// List returns every device the backends can see, and the backends that can't run. One that didn't answer in time is
// both: its devices are the ones it last listed, as simctl takes longer than that while a simulator boots.
func (h *Hub) List(ctx context.Context) ([]device.Info, []Problem) {
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		list     = []device.Info{}
		problems []Problem
	)
	for _, b := range h.backends {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(ctx, h.listWait)
			defer cancel()
			err := b.Available(ctx)
			var got []device.Info
			if err == nil {
				got, err = b.List(ctx)
			}
			mu.Lock()
			defer mu.Unlock()
			h.mu.Lock()
			defer h.mu.Unlock()
			if err != nil {
				problems = append(problems, Problem{Platform: b.Platform(), Message: err.Error()})
				if ctx.Err() == nil {
					delete(h.last, b.Platform())
				}
				list = append(list, h.last[b.Platform()]...)
				return
			}
			h.last[b.Platform()] = got
			list = append(list, got...)
		}()
	}
	wg.Wait()
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Booted != list[j].Booted {
			return list[i].Booted
		}
		return list[i].Platform < list[j].Platform
	})
	return list, problems
}

// Requirements lists what each backend that can say needs on this machine.
func (h *Hub) Requirements(ctx context.Context) map[device.Platform][]device.Requirement {
	out := map[device.Platform][]device.Requirement{}
	for _, b := range h.backends {
		if c, ok := b.(device.Checker); ok {
			out[b.Platform()] = c.Requirements(ctx)
		}
	}
	return out
}

// Acquire opens id, or joins its open session. Call release when done with it.
func (h *Hub) Acquire(ctx context.Context, id string) (device.Session, func(), error) {
	h.mu.Lock()
	if h.busy[id] {
		h.mu.Unlock()
		return nil, nil, device.ErrBusy
	}
	e, ok := h.open[id]
	if !ok {
		e = &entry{ready: make(chan struct{})}
		h.open[id] = e
		go h.start(id, e)
	}
	e.users++
	if e.timer != nil {
		e.timer.Stop()
		e.timer = nil
	}
	h.mu.Unlock()
	select {
	case <-e.ready:
	case <-ctx.Done():
		h.release(id, e)
		return nil, nil, ctx.Err()
	}
	if e.err != nil {
		h.release(id, e)
		return nil, nil, e.err
	}
	var once sync.Once
	return e.sess, func() { once.Do(func() { h.release(id, e) }) }, nil
}

func (h *Hub) start(id string, e *entry) {
	defer close(e.ready)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	list, _ := h.List(ctx)
	for _, info := range list {
		if info.ID != id {
			continue
		}
		for _, b := range h.backends {
			if b.Platform() == info.Platform {
				e.sess, e.err = b.Open(ctx, id)
				return
			}
		}
	}
	e.err = device.ErrNotFound
}

func (h *Hub) release(id string, e *entry) {
	h.mu.Lock()
	defer h.mu.Unlock()
	e.users--
	if e.users > 0 {
		return
	}
	select {
	case <-e.ready:
	default:
		// Still opening: start will finish, and the next Acquire or a later release closes it.
		e.timer = time.AfterFunc(h.linger, func() { h.expire(id, e) })
		return
	}
	if e.err != nil {
		delete(h.open, id)
		return
	}
	e.timer = time.AfterFunc(h.linger, func() { h.expire(id, e) })
}

func (h *Hub) expire(id string, e *entry) {
	h.mu.Lock()
	if e.users > 0 || h.open[id] != e {
		h.mu.Unlock()
		return
	}
	delete(h.open, id)
	h.mu.Unlock()
	<-e.ready
	if e.sess != nil {
		e.sess.Close()
	}
}

// Close closes every open session.
func (h *Hub) Close() error {
	h.mu.Lock()
	open := h.open
	h.open = map[string]*entry{}
	h.mu.Unlock()
	var errs []error
	for _, e := range open {
		if e.timer != nil {
			e.timer.Stop()
		}
		<-e.ready
		if e.sess != nil {
			errs = append(errs, e.sess.Close())
		}
	}
	return errors.Join(errs...)
}
