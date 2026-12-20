package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mingo023/zoes-device/device"
)

func extraTools(t *toolset) []Tool {
	return []Tool{
		{Name: "device_app", Description: "Which app is in front, with its id, version and process, and the CPU and memory it uses now.",
			Schema: schema(""), Run: t.app},
		{Name: "device_settings", Description: "Read the device's settings (appearance, text size, contrast, reduce motion, color filters…) with the values each takes. Pass key and value to change one.",
			Schema: schema(`"key":{"type":"string"},"value":{"type":"string"}`), Run: t.settings},
		{Name: "device_rotate", Description: "Turn the device.",
			Schema: schema(`"orientation":{"type":"string","enum":["portrait","portrait_upside_down","landscape_left","landscape_right"]}`, "orientation"), Run: t.rotate},
	}
}

func (t *toolset) app(ctx context.Context, args json.RawMessage) (any, error) {
	return t.with(ctx, args, "", func(ctx context.Context, s device.Session) (any, error) {
		a, ok := s.(device.Apps)
		if !ok {
			return nil, device.ErrUnsupported
		}
		watch, cancel := context.WithCancel(ctx)
		defer cancel()
		ch, err := a.WatchApps(watch)
		if err != nil {
			return nil, err
		}
		app, ok := <-ch
		if !ok {
			return nil, fmt.Errorf("couldn't tell which app is in front")
		}
		out := map[string]any{"app": app}
		if app.PID != 0 {
			if u, err := a.Usage(ctx, app); err == nil {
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
