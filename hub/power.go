package hub

import (
	"context"
	"time"

	"github.com/mingo023/zoes-device/device"
)

// powerWait bounds turning a device off or erasing it, which goes on when whoever asked leaves.
const powerWait = 2 * time.Minute

// Running opens id as Acquire does, but only while it runs: a viewer that comes back to a device someone turned off
// doesn't start it again.
func (h *Hub) Running(ctx context.Context, id string) (device.Session, func(), error) {
	h.mu.Lock()
	_, open := h.open[id]
	h.mu.Unlock()
	if !open {
		info, _, err := h.find(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		if !info.Booted {
			return nil, nil, device.ErrNotBooted
		}
	}
	return h.Acquire(ctx, id)
}

func (h *Hub) find(ctx context.Context, id string) (device.Info, device.Backend, error) {
	list, _ := h.List(ctx)
	for _, info := range list {
		if info.ID != id {
			continue
		}
		for _, b := range h.backends {
			if b.Platform() == info.Platform {
				return info, b, nil
			}
		}
	}
	return device.Info{}, nil, device.ErrNotFound
}

// Shutdown turns id off, for everyone who has it open.
func (h *Hub) Shutdown(ctx context.Context, id string) error {
	return h.power(ctx, id, func(ctx context.Context, p device.Power, info device.Info) error {
		if !info.Booted {
			return nil
		}
		return p.Shutdown(ctx, id)
	})
}

// Erase deletes everything on id, and returns the id it has now that it is off.
func (h *Hub) Erase(ctx context.Context, id string) (string, error) {
	now := id
	err := h.power(ctx, id, func(ctx context.Context, p device.Power, _ device.Info) (err error) {
		now, err = p.Erase(ctx, id)
		return err
	})
	return now, err
}

// runs says whether e is a session of the device that goes by id now: an emulator opened by its AVD's name runs under
// its serial.
func (e *entry) runs(id string) bool {
	select {
	case <-e.ready:
		return e.sess != nil && e.sess.Info().ID == id
	default:
		return false
	}
}

func (h *Hub) power(ctx context.Context, id string, do func(context.Context, device.Power, device.Info) error) error {
	info, b, err := h.find(ctx, id)
	if err != nil {
		return err
	}
	p, ok := b.(device.Power)
	if !ok || info.Kind == device.Physical {
		return device.ErrUnsupported
	}
	h.mu.Lock()
	if h.busy[id] {
		h.mu.Unlock()
		return device.ErrBusy
	}
	h.busy[id] = true
	var open []*entry
	for at, e := range h.open {
		if at == id || e.runs(id) {
			open = append(open, e)
			delete(h.open, at)
		}
	}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.busy, id)
		h.mu.Unlock()
	}()
	for _, e := range open {
		// One still starting is waited for, since its device can't be stopped halfway.
		<-e.ready
		if e.sess != nil {
			e.sess.Close()
		}
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), powerWait)
	defer cancel()
	if err := do(ctx, p, info); err != nil {
		return err
	}
	if h.OnDown != nil {
		h.OnDown(id)
	}
	return nil
}

// Offers is the devices that can be added here, one for each platform that can.
func (h *Hub) Offers(ctx context.Context) []device.Offer {
	offers := []device.Offer{}
	for _, b := range h.backends {
		if m, ok := b.(device.Maker); ok {
			offers = append(offers, m.Offer(ctx))
		}
	}
	return offers
}

// Create adds a device of platform, off.
func (h *Hub) Create(ctx context.Context, platform device.Platform) (device.Info, error) {
	for _, b := range h.backends {
		if m, ok := b.(device.Maker); ok && b.Platform() == platform {
			return m.Create(ctx)
		}
	}
	return device.Info{}, device.ErrUnsupported
}
