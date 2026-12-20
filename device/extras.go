package device

import "context"

// What follows is optional. A session or backend implements the interfaces it can; a client checks with a type
// assertion and leaves the feature out when it's missing.

// App is an app on a device.
type App struct {
	// ID is the bundle id on iOS, the package on Android.
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	// PID is the app's process, when it runs; on a simulator it is a process of this Mac.
	PID int `json:"pid,omitempty"`
	// Home is the home screen or launcher rather than an app.
	Home bool `json:"home,omitempty"`
}

// Usage is what an app takes of its machine now.
type Usage struct {
	// CPU is in percent of one core.
	CPU   float64 `json:"cpu"`
	MemMB int     `json:"memMB"`
}

// Apps follows the app in front.
type Apps interface {
	// WatchApps sends the app in front now, then each time another comes in front, until ctx ends.
	WatchApps(ctx context.Context) (<-chan App, error)
	// AppIcon is a PNG of the app's icon, or ErrNotFound when it has none a browser can show.
	AppIcon(ctx context.Context, id string) ([]byte, error)
	Usage(ctx context.Context, app App) (Usage, error)
}

// Installer is what a device can do with the apps its user put on it; the system's own are left out.
type Installer interface {
	// Installed are those apps by name, each with a PID when it runs.
	Installed(ctx context.Context) ([]App, error)
	// Install puts the app at path on the device, over an older one with its data kept: an .apk on Android, a .app
	// built for the simulator on iOS. It returns the app's id.
	Install(ctx context.Context, path string) (string, error)
	Launch(ctx context.Context, id string) error
	Terminate(ctx context.Context, id string) error
	// Uninstall removes an app and its data.
	Uninstall(ctx context.Context, id string) error
}

// SettingKind says how a page shows a setting: a choice of a few options, an on/off toggle, or steps along a range.
type SettingKind string

const (
	Choice SettingKind = "choice"
	Toggle SettingKind = "toggle"
	Steps  SettingKind = "steps"
)

// Setting is one device-wide setting, such as appearance or text size. A toggle's values are "on" and "off".
type Setting struct {
	Key     string      `json:"key"`
	Label   string      `json:"label"`
	Kind    SettingKind `json:"kind"`
	Options []Option    `json:"options,omitempty"`
}

type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Allowed says whether value is one the setting named key lists. Callers check it before SetSetting, since
// backends pass values on to device tools.
func Allowed(list []Setting, key, value string) bool {
	for _, st := range list {
		if st.Key != key {
			continue
		}
		if st.Kind == Toggle {
			return value == "on" || value == "off"
		}
		for _, o := range st.Options {
			if o.Value == value {
				return true
			}
		}
	}
	return false
}

// Settings reads and changes device-wide settings.
type Settings interface {
	// Settings lists what this device can change, in the order to show them.
	Settings() []Setting
	// ReadSettings maps each setting's key to its value now.
	ReadSettings(ctx context.Context) (map[string]string, error)
	SetSetting(ctx context.Context, key, value string) error
}

type Orientation string

const (
	Portrait           Orientation = "portrait"
	PortraitUpsideDown Orientation = "portrait_upside_down"
	LandscapeLeft      Orientation = "landscape_left"
	LandscapeRight     Orientation = "landscape_right"
)

// Rotator turns the device. Screen follows the new orientation once the device has turned.
type Rotator interface {
	Rotate(ctx context.Context, o Orientation) error
}

// Key is one key going down or up. Code is a DOM KeyboardEvent.code, such as "KeyA", "Enter" or "ArrowLeft", so
// browsers can send what they get; a backend ignores codes it has no key for.
type Key struct {
	Code string `json:"code"`
	Down bool   `json:"down"`
}

// Keyboard sends single keys, for keys text can't carry (arrows, escape) and for holding modifiers.
type Keyboard interface {
	Key(ctx context.Context, k Key) error
}

// Requirement is one tool a backend needs on this machine.
type Requirement struct {
	Name string `json:"name"`
	Why  string `json:"why"`
	// Found is the installed version, empty when it's missing.
	Found string `json:"found,omitempty"`
	// Install is a command that installs it, when there is one.
	Install string `json:"install,omitempty"`
}

// Checker says what a backend needs and what is installed, for a page to walk someone through setup.
type Checker interface {
	Requirements(ctx context.Context) []Requirement
}

// Power turns a backend's virtual devices off and makes them new again. A device's id may change as it turns off: an
// emulator's is its adb serial only while it runs.
type Power interface {
	// Shutdown turns a device off, and returns once it is.
	Shutdown(ctx context.Context, id string) error
	// Erase deletes everything on a device, turning it off first. It returns the device's id now that it is off.
	Erase(ctx context.Context, id string) (string, error)
}

// Maker adds virtual devices to this machine.
type Maker interface {
	// Offer is what Create would add.
	Offer(ctx context.Context) Offer
	// Create adds a common phone on the newest system installed here, and leaves it off.
	Create(ctx context.Context) (Info, error)
}

// Offer is a device that can be made, or what is missing for it.
type Offer struct {
	Platform Platform `json:"platform"`
	Name     string   `json:"name"`
	OS       string   `json:"os,omitempty"`
	// Missing is why it can't be made, and Fix what to ask someone, or their agent, to do about it.
	Missing string `json:"missing,omitempty"`
	Fix     string `json:"fix,omitempty"`
}
