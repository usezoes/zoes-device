package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/mingo023/zoes-device/device"
)

func extraTools(t *toolset) []Tool {
	return []Tool{
		{Name: "device_logs", Description: "Read what an app logged lately, the newest last: the app in front, unless app names another, or is \"*\" for the whole device. Narrow it with level and contains.",
			Schema: schema(`"app":{"type":"string","description":"App id from device_app."},"level":{"type":"string","enum":["debug","info","warn","error","fatal"],"description":"The least level to show."},"contains":{"type":"string"},"minutes":{"type":"integer","minimum":1,"maximum":60,"description":"How far back; 5 unless given."},"limit":{"type":"integer","minimum":1,"maximum":500,"description":"The most lines; 100 unless given."}`), Run: t.logs},
		{Name: "device_crashes", Description: "List the apps that crashed or stopped answering lately, the newest first: why, where in the app's own code, and the stack of the newest. An iPhone's report comes up to a minute after the app died.",
			Schema: schema(`"app":{"type":"string","description":"Only this app's."}`), Run: t.crashes},
		{Name: "device_app", Description: "Which app is in front, with its id, version and process, and the CPU and memory it uses now.",
			Schema: schema(""), Run: t.app},
		{Name: "device_settings", Description: "Read the device's settings (appearance, text size, contrast, reduce motion, color filters…) with the values each takes. Pass key and value to change one.",
			Schema: schema(`"key":{"type":"string"},"value":{"type":"string"}`), Run: t.settings},
		{Name: "device_key", Description: "Press a key of a keyboard, for what text can't carry: Enter, Backspace, Tab, ArrowDown. Several are held together, as ControlLeft and KeyA. Keys are DOM KeyboardEvent codes.",
			Schema: schema(`"keys":{"type":"array","minItems":1,"maxItems":4,"items":{"type":"string"}}`, "keys"), Run: t.key},
		{Name: "device_rotate", Description: "Turn the device.",
			Schema: schema(`"orientation":{"type":"string","enum":["portrait","portrait_upside_down","landscape_left","landscape_right"]}`, "orientation"), Run: t.rotate},
	}
}

// inFront is the app on s's screen.
func inFront(ctx context.Context, s device.Session) (device.App, error) {
	a, ok := s.(device.Apps)
	if !ok {
		return device.App{}, device.ErrUnsupported
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ch, err := a.WatchApps(ctx)
	if err != nil {
		return device.App{}, err
	}
	app, ok := <-ch
	if !ok {
		return device.App{}, fmt.Errorf("couldn't tell which app is in front")
	}
	return app, nil
}

func (t *toolset) app(ctx context.Context, args json.RawMessage) (any, error) {
	return t.with(ctx, args, "", func(ctx context.Context, s device.Session) (any, error) {
		app, err := inFront(ctx, s)
		if err != nil {
			return nil, err
		}
		out := map[string]any{"app": app}
		if app.PID != 0 {
			if u, err := s.(device.Apps).Usage(ctx, app); err == nil {
				out["usage"] = u
			}
		}
		return out, nil
	})
}

func (t *toolset) settings(ctx context.Context, args json.RawMessage) (any, error) {
	var a struct{ Key, Value string }
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, err
	}
	does := ""
	if a.Key != "" {
		does = "Changing " + strings.ReplaceAll(a.Key, "_", " ")
	}
	return t.with(ctx, args, does, func(ctx context.Context, s device.Session) (any, error) {
		st, ok := s.(device.Settings)
		if !ok {
			return nil, device.ErrUnsupported
		}
		if a.Key != "" {
			if !device.Allowed(st.Settings(), a.Key, a.Value) {
				return nil, fmt.Errorf("no setting %q with value %q; call device_settings without key to see them", a.Key, a.Value)
			}
			if err := st.SetSetting(ctx, a.Key, a.Value); err != nil {
				return nil, err
			}
		}
		values, err := st.ReadSettings(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]any{"settings": st.Settings(), "values": values}, nil
	})
}

func (t *toolset) rotate(ctx context.Context, args json.RawMessage) (any, error) {
	var a struct{ Orientation device.Orientation }
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, err
	}
	return t.with(ctx, args, "Turning it", func(ctx context.Context, s device.Session) (any, error) {
		r, ok := s.(device.Rotator)
		if !ok {
			return nil, device.ErrUnsupported
		}
		return "Turned to " + string(a.Orientation), r.Rotate(ctx, a.Orientation)
	})
}

func (t *toolset) key(ctx context.Context, args json.RawMessage) (any, error) {
	var a struct{ Keys []string }
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, err
	}
	if len(a.Keys) == 0 {
		return nil, errors.New("pass keys")
	}
	return t.with(ctx, args, "Pressing "+strings.Join(a.Keys, " + "), func(ctx context.Context, s device.Session) (any, error) {
		kb, ok := s.(device.Keyboard)
		if !ok {
			return nil, device.ErrUnsupported
		}
		return "Pressed " + strings.Join(a.Keys, " + "), chord(ctx, kb, a.Keys)
	})
}

// chord holds keys down together and lets them go, the last one first. Those down are let go even when ctx ends.
func chord(ctx context.Context, kb device.Keyboard, keys []string) error {
	var err error
	down := 0
	for ; down < len(keys) && err == nil; down++ {
		err = kb.Key(ctx, device.Key{Code: keys[down], Down: true})
	}
	for down--; down >= 0; down-- {
		err = errors.Join(err, kb.Key(context.WithoutCancel(ctx), device.Key{Code: keys[down]}))
	}
	return err
}
