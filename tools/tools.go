// Package tools is what an agent can do with a device. Each Tool is plain data and a function, so a host with its
// own MCP server (Zoes's pocketd) can register them as they are; package mcp serves them over stdio for any other.
package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"time"

	"github.com/mingo023/zoes-device/device"
	"github.com/mingo023/zoes-device/hub"
)

type Tool struct {
	Name        string
	Description string
	// Schema is the JSON Schema of the arguments.
	Schema string
	Run    func(ctx context.Context, args json.RawMessage) (any, error)
}

// Image is a result an MCP server sends as image content.
type Image struct {
	Data     []byte
	MimeType string
}

const deviceProp = `"device":{"type":"string","description":"Device id from device_list. Optional when exactly one device is running."}`

func schema(props string, required ...string) string {
	if props == "" {
		props = deviceProp
	} else {
		props = deviceProp + "," + props
	}
	req, _ := json.Marshal(required)
	if len(required) == 0 {
		req = []byte("[]")
	}
	return `{"type":"object","additionalProperties":false,"properties":{` + props + `},"required":` + string(req) + `}`
}

func Tools(h *hub.Hub) []Tool {
	t := &toolset{h: h}
	return append([]Tool{
		{Name: "device_list", Description: "List the iOS simulators and Android emulators or phones this machine can show, and which are running.",
			Schema: `{"type":"object","additionalProperties":false,"properties":{}}`, Run: t.list},
		{Name: "device_screenshot", Description: "See the device's screen now, as an image.", Schema: schema(""), Run: t.screenshot},
		{Name: "device_ui", Description: "Read the screen as a list of accessibility elements: type, label, id and where it is (x, y, w, h as fractions of the screen). Prefer this to a screenshot for finding what to tap.",
			Schema: schema(""), Run: t.ui},
		{Name: "device_tap", Description: "Tap an element by its label or id from device_ui, or a point given as fractions of the screen (0 to 1 from the top left).",
			Schema: schema(`"label":{"type":"string"},"id":{"type":"string"},"x":{"type":"number","minimum":0,"maximum":1},"y":{"type":"number","minimum":0,"maximum":1}`), Run: t.tap},
		{Name: "device_swipe", Description: "Drag one finger between two points given as fractions of the screen, to scroll or swipe.",
			Schema: schema(`"from_x":{"type":"number","minimum":0,"maximum":1},"from_y":{"type":"number","minimum":0,"maximum":1},"to_x":{"type":"number","minimum":0,"maximum":1},"to_y":{"type":"number","minimum":0,"maximum":1},"duration_ms":{"type":"integer","minimum":50,"maximum":5000}`, "from_x", "from_y", "to_x", "to_y"),
			Run:    t.swipe},
		{Name: "device_type", Description: "Type text into the focused field. Tap the field first.", Schema: schema(`"text":{"type":"string","maxLength":2000}`, "text"), Run: t.typeText},
		{Name: "device_press", Description: "Press a hardware button. back and app_switch are Android only.",
			Schema: schema(`"button":{"type":"string","enum":["home","lock","volume_up","volume_down","back","app_switch"]}`, "button"), Run: t.press},
	}, extraTools(t)...)
}

type toolset struct{ h *hub.Hub }

type target struct {
	Device string `json:"device"`
}

// with opens the device the arguments name, or the only running one.
func (t *toolset) with(ctx context.Context, args json.RawMessage, do func(device.Session) (any, error)) (any, error) {
	var a target
	json.Unmarshal(args, &a)
	id := a.Device
	if id == "" {
		list, _ := t.h.List(ctx)
		var running []device.Info
		for _, d := range list {
			if d.Booted {
				running = append(running, d)
			}
		}
		switch len(running) {
		case 0:
			return nil, errors.New("no device is running; start a simulator or emulator, or pass device from device_list")
		case 1:
			id = running[0].ID
		default:
			names := make([]string, len(running))
			for i, d := range running {
				names[i] = fmt.Sprintf("%s (%s)", d.Name, d.ID)
			}
			return nil, fmt.Errorf("several devices are running, pass device: %s", strings.Join(names, ", "))
		}
	}
	sess, release, err := t.h.Acquire(ctx, id)
	if err != nil {
		return nil, err
	}
	defer release()
	return do(sess)
}

func (t *toolset) list(ctx context.Context, _ json.RawMessage) (any, error) {
	list, problems := t.h.List(ctx)
	return map[string]any{"devices": list, "problems": problems}, nil
}

// screenshotEdge keeps an image small enough for a model to take in, and still readable.
const screenshotEdge = 1200

func (t *toolset) screenshot(ctx context.Context, args json.RawMessage) (any, error) {
	return t.with(ctx, args, func(s device.Session) (any, error) {
		b, err := s.Screenshot(ctx)
		if err != nil {
			return nil, err
		}
		return shrink(b)
	})
}

func shrink(pngData []byte) (Image, error) {
	img, err := png.Decode(bytes.NewReader(pngData))
	if err != nil {
		return Image{}, err
	}
	b := img.Bounds()
	scale := min(1, float64(screenshotEdge)/float64(max(b.Dx(), b.Dy())))
	w, h := max(1, int(float64(b.Dx())*scale)), max(1, int(float64(b.Dy())*scale))
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			out.Set(x, y, img.At(b.Min.X+int(float64(x)/scale), b.Min.Y+int(float64(y)/scale)))
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: 82}); err != nil {
		return Image{}, err
	}
	return Image{Data: buf.Bytes(), MimeType: "image/jpeg"}, nil
}

func (t *toolset) ui(ctx context.Context, args json.RawMessage) (any, error) {
	return t.with(ctx, args, func(s device.Session) (any, error) {
		els, err := s.UI(ctx)
		if err != nil {
			return nil, err
		}
		return describe(els), nil
	})
}

// describe writes one line per element that carries a label, id or value: what a model needs to pick a target.
func describe(els []device.Element) string {
	var b strings.Builder
	for _, e := range els {
		if e.Label == "" && e.ID == "" && e.Value == "" {
			continue
		}
		fmt.Fprintf(&b, "%s", e.Type)
		if e.Label != "" {
			fmt.Fprintf(&b, " %q", e.Label)
		}
		if e.ID != "" {
			fmt.Fprintf(&b, " id=%s", e.ID)
		}
		if e.Value != "" {
			fmt.Fprintf(&b, " value=%q", e.Value)
		}
		if !e.Enabled {
			b.WriteString(" disabled")
		}
		fmt.Fprintf(&b, " at x=%.3f y=%.3f w=%.3f h=%.3f\n", e.Frame.X, e.Frame.Y, e.Frame.W, e.Frame.H)
	}
	if b.Len() == 0 {
		return "No labelled elements on screen."
	}
	return b.String()
}

type tapArgs struct {
	Label string   `json:"label"`
	ID    string   `json:"id"`
	X     *float64 `json:"x"`
	Y     *float64 `json:"y"`
}

func (t *toolset) tap(ctx context.Context, args json.RawMessage) (any, error) {
	var a tapArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, err
	}
	return t.with(ctx, args, func(s device.Session) (any, error) {
		x, y, err := a.point(ctx, s)
		if err != nil {
			return nil, err
		}
		if err := s.Touch(ctx, device.Touch{Phase: device.Down, X: x, Y: y}); err != nil {
			return nil, err
		}
		time.Sleep(50 * time.Millisecond)
		if err := s.Touch(ctx, device.Touch{Phase: device.Up, X: x, Y: y}); err != nil {
			return nil, err
		}
		return fmt.Sprintf("Tapped at x=%.3f y=%.3f", x, y), nil
	})
}

func (a tapArgs) point(ctx context.Context, s device.Session) (float64, float64, error) {
	if a.Label == "" && a.ID == "" {
		if a.X == nil || a.Y == nil {
			return 0, 0, errors.New("pass label, id, or x and y")
		}
		return *a.X, *a.Y, nil
	}
	els, err := s.UI(ctx)
	if err != nil {
		return 0, 0, err
	}
	e, err := find(els, a.Label, a.ID)
	if err != nil {
		return 0, 0, err
	}
	return e.Frame.X + e.Frame.W/2, e.Frame.Y + e.Frame.H/2, nil
}

// find prefers an exact id, then an exact label, then a label that contains the text, ignoring case.
func find(els []device.Element, label, id string) (device.Element, error) {
	for _, e := range els {
		if id != "" && e.ID == id {
			return e, nil
		}
	}
	if label != "" {
		for _, e := range els {
			if strings.EqualFold(e.Label, label) {
				return e, nil
			}
		}
		for _, e := range els {
			if strings.Contains(strings.ToLower(e.Label), strings.ToLower(label)) {
				return e, nil
			}
		}
	}
	return device.Element{}, fmt.Errorf("nothing on screen matches %q; read device_ui", label+id)
}

type swipeArgs struct {
	FromX      float64 `json:"from_x"`
	FromY      float64 `json:"from_y"`
	ToX        float64 `json:"to_x"`
	ToY        float64 `json:"to_y"`
	DurationMS int     `json:"duration_ms"`
}

func (t *toolset) swipe(ctx context.Context, args json.RawMessage) (any, error) {
	var a swipeArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, err
	}
	if a.DurationMS == 0 {
		a.DurationMS = 300
	}
	return t.with(ctx, args, func(s device.Session) (any, error) {
		steps := max(2, a.DurationMS/16)
		for i := 0; i <= steps; i++ {
			f := float64(i) / float64(steps)
			phase := device.Move
			switch i {
			case 0:
				phase = device.Down
			case steps:
				phase = device.Up
			}
			if err := s.Touch(ctx, device.Touch{Phase: phase, X: a.FromX + (a.ToX-a.FromX)*f, Y: a.FromY + (a.ToY-a.FromY)*f}); err != nil {
				return nil, err
			}
			if i < steps {
				time.Sleep(time.Duration(a.DurationMS) * time.Millisecond / time.Duration(steps))
			}
		}
		return "Swiped", nil
	})
}

func (t *toolset) typeText(ctx context.Context, args json.RawMessage) (any, error) {
	var a struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, err
	}
	return t.with(ctx, args, func(s device.Session) (any, error) {
		return "Typed", s.Type(ctx, a.Text)
	})
}

func (t *toolset) press(ctx context.Context, args json.RawMessage) (any, error) {
	var a struct {
		Button string `json:"button"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, err
	}
	return t.with(ctx, args, func(s device.Session) (any, error) {
		return "Pressed " + a.Button, s.Press(ctx, device.Button(a.Button))
	})
}
