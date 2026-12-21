package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/mingo023/zoes-device/device"
)

func appTools(t *toolset) []Tool {
	app := `"app":{"type":"string","description":"App id from device_apps."}`
	return []Tool{
		{Name: "device_apps", Description: "List the apps someone installed on the device, with their ids; one with a pid runs.", Schema: schema(""), Run: t.apps},
		{Name: "device_install", Description: "Install an app from a file on the machine the device is on, over an older one with its data kept, and open it: an .apk on Android, a .app built for the simulator on iOS.",
			Schema: schema(`"path":{"type":"string","description":"Absolute path."},"open":{"type":"boolean","description":"False to only install it."}`, "path"), Run: t.install},
		{Name: "device_open_app", Description: "Bring an app to the front, opening it if it isn't running. restart closes it first, to start afresh.",
			Schema: schema(app+`,"restart":{"type":"boolean"}`, "app"), Run: t.openApp},
		{Name: "device_close_app", Description: "Force an app to close.", Schema: schema(app, "app"), Run: t.closeApp},
	}
}

func (t *toolset) withInstaller(ctx context.Context, args json.RawMessage, does string, do func(context.Context, device.Installer) (any, error)) (any, error) {
	return t.with(ctx, args, does, func(ctx context.Context, s device.Session) (any, error) {
		in, ok := s.(device.Installer)
		if !ok {
			return nil, device.ErrUnsupported
		}
		return do(ctx, in)
	})
}

func (t *toolset) apps(ctx context.Context, args json.RawMessage) (any, error) {
	return t.withInstaller(ctx, args, "", func(ctx context.Context, in device.Installer) (any, error) {
		apps, err := in.Installed(ctx)
		return map[string]any{"apps": apps}, err
	})
}

func (t *toolset) install(ctx context.Context, args json.RawMessage) (any, error) {
	var a struct {
		Path string
		Open *bool
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, err
	}
	if !filepath.IsAbs(a.Path) {
		return nil, errors.New("pass an absolute path")
	}
	if _, err := os.Stat(a.Path); err != nil {
		return nil, fmt.Errorf("no app at %s on the machine this device is on", a.Path)
	}
	name := filepath.Base(a.Path)
	return t.withInstaller(ctx, args, "Installing "+name, func(ctx context.Context, in device.Installer) (any, error) {
		id, err := in.Install(ctx, a.Path)
		if err != nil {
			return nil, err
		}
		if a.Open != nil && !*a.Open {
			return "Installed " + id, nil
		}
		if err := in.Launch(ctx, id); err != nil {
			return fmt.Sprintf("Installed %s, but it didn't open: %v", id, err), nil
		}
		return "Installed and opened " + id, nil
	})
}

type appArgs struct {
	App     string
	Restart bool
}

func (t *toolset) openApp(ctx context.Context, args json.RawMessage) (any, error) {
	var a appArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, err
	}
	return t.withInstaller(ctx, args, "Opening "+a.App, func(ctx context.Context, in device.Installer) (any, error) {
		if a.Restart {
			if err := in.Terminate(ctx, a.App); err != nil {
				return nil, err
			}
		}
		return "Opened " + a.App, in.Launch(ctx, a.App)
	})
}

func (t *toolset) closeApp(ctx context.Context, args json.RawMessage) (any, error) {
	var a appArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, err
	}
	return t.withInstaller(ctx, args, "Closing "+a.App, func(ctx context.Context, in device.Installer) (any, error) {
		return "Closed " + a.App, in.Terminate(ctx, a.App)
	})
}
