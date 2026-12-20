package tools

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/mingo023/zoes-device/device"
	"github.com/mingo023/zoes-device/hub"
)

// phone is an emulator opened by its AVD's name, and the touches it got.
type phone struct {
	device.Session
	touches chan device.Touch
}

func (p *phone) Platform() device.Platform       { return device.Android }
func (p *phone) Available(context.Context) error { return nil }
func (p *phone) List(context.Context) ([]device.Info, error) {
	return []device.Info{{ID: "avd:Pixel", Platform: device.Android}}, nil
}
func (p *phone) Open(context.Context, string) (device.Session, error) {
	return p, nil
}
func (p *phone) Info() device.Info { return device.Info{ID: "emulator-5554", Booted: true} }
func (p *phone) Close() error      { return nil }
func (p *phone) Touch(ctx context.Context, t device.Touch) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	p.touches <- t
	return nil
}
func (p *phone) Type(context.Context, string) error { return nil }

func run(t *testing.T, p *phone, g Guard, tool, args string) error {
	t.Helper()
	h := hub.New(p)
	t.Cleanup(func() { h.Close() })
	list := Guarded(h, g)
	i := slices.IndexFunc(list, func(t Tool) bool { return t.Name == tool })
	_, err := list[i].Run(t.Context(), json.RawMessage(args))
	return err
}

func TestAGuardIsAskedAboutTheDeviceAsItRunsAndToldHowTheCallWent(t *testing.T) {
	var asked, does string
	ended := errors.New("not told")
	g := func(ctx context.Context, device, what string) (context.Context, func(error), error) {
		asked, does = device, what
		return ctx, func(err error) { ended = err }, nil
	}
	if err := run(t, &phone{touches: make(chan device.Touch, 8)}, g, "device_tap", `{"device":"avd:Pixel","x":0.1,"y":0.2}`); err != nil {
		t.Fatal(err)
	}
	if asked != "emulator-5554" || does != "Tapping" || ended != nil {
		t.Fatalf("%q %q %v", asked, does, ended)
	}
}

func TestARefusedCallDoesNothing(t *testing.T) {
	p, no := &phone{touches: make(chan device.Touch, 8)}, errors.New("taken")
	g := func(ctx context.Context, _, _ string) (context.Context, func(error), error) { return ctx, nil, no }
	if err := run(t, p, g, "device_tap", `{"device":"avd:Pixel","x":0.1,"y":0.2}`); !errors.Is(err, no) || len(p.touches) != 0 {
		t.Fatalf("%v, %d touches", err, len(p.touches))
	}
}

func TestASwipeStoppedHalfwayLiftsTheFinger(t *testing.T) {
	p := &phone{touches: make(chan device.Touch, 400)}
	g := func(ctx context.Context, _, _ string) (context.Context, func(error), error) {
		ctx, stop := context.WithCancel(ctx)
		p.touches <- device.Touch{}
		go func() {
			for len(p.touches) < 6 {
				time.Sleep(time.Millisecond)
			}
			stop()
		}()
		return ctx, func(error) {}, nil
	}
	err := run(t, p, g, "device_swipe", `{"device":"avd:Pixel","from_x":0,"from_y":0,"to_x":1,"to_y":1,"duration_ms":5000}`)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	close(p.touches)
	var last device.Touch
	for last = range p.touches {
	}
	if last.Phase != device.Up || last.X == 0 || last.X > 0.5 {
		t.Fatalf("%+v", last)
	}
}

func (p *phone) Shutdown(context.Context, string) error        { return nil }
func (p *phone) Erase(context.Context, string) (string, error) { return "", nil }

func TestTurningADeviceOffIsPutToTheGuardWithoutOpeningIt(t *testing.T) {
	var asked string
	g := func(ctx context.Context, device, what string) (context.Context, func(error), error) {
		asked = device + " " + what
		return ctx, func(error) {}, nil
	}
	if err := run(t, &phone{}, g, "device_shutdown", `{"device":"avd:Pixel"}`); err != nil || asked != "avd:Pixel Turning it off" {
		t.Fatalf("%v %q", err, asked)
	}
	no := errors.New("another agent has it")
	g = func(ctx context.Context, _, _ string) (context.Context, func(error), error) { return ctx, nil, no }
	if err := run(t, &phone{}, g, "device_shutdown", `{"device":"avd:Pixel"}`); !errors.Is(err, no) {
		t.Fatal(err)
	}
}
