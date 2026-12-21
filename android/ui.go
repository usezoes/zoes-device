package android

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"

	"github.com/mingo023/zoes-device/device"
)

type uiNode struct {
	Class     string   `xml:"class,attr"`
	Text      string   `xml:"text,attr"`
	Desc      string   `xml:"content-desc,attr"`
	ID        string   `xml:"resource-id,attr"`
	Clickable bool     `xml:"clickable,attr"`
	Enabled   bool     `xml:"enabled,attr"`
	Password  bool     `xml:"password,attr"`
	Bounds    string   `xml:"bounds,attr"`
	Children  []uiNode `xml:"node"`
}

type uiHierarchy struct {
	Nodes []uiNode `xml:"node"`
}

func (s *session) UI(ctx context.Context) ([]device.Element, error) {
	s.uiMu.Lock()
	defer s.uiMu.Unlock()
	if err := s.refreshScreen(ctx); err != nil {
		return nil, err
	}
	out, err := adb(ctx, "-s", s.info.ID, "exec-out", "uiautomator", "dump", "/dev/stdout")
	if err != nil {
		return nil, err
	}
	return flattenUI(out, s.Screen())
}

// flattenUI turns a uiautomator dump into elements in document order. Layout containers that say nothing (no text,
// description or id) and can't be clicked are left out.
func flattenUI(dump []byte, screen device.Screen) ([]device.Element, error) {
	// The dump is followed by a status line, which the decoder never reads.
	var h uiHierarchy
	if err := xml.NewDecoder(bytes.NewReader(dump)).Decode(&h); err != nil {
		return nil, fmt.Errorf("can't read the uiautomator dump: %w", err)
	}
	var els []device.Element
	var walk func(nodes []uiNode)
	walk = func(nodes []uiNode) {
		for _, n := range nodes {
			if n.Text != "" || n.Desc != "" || n.ID != "" || n.Clickable {
				if el, ok := n.element(screen); ok {
					els = append(els, el)
				}
			}
			walk(n.Children)
		}
	}
	walk(h.Nodes)
	return els, nil
}

func (n uiNode) element(screen device.Screen) (device.Element, bool) {
	var x1, y1, x2, y2 int
	if _, err := fmt.Sscanf(n.Bounds, "[%d,%d][%d,%d]", &x1, &y1, &x2, &y2); err != nil || screen.Width == 0 || screen.Height == 0 {
		return device.Element{}, false
	}
	w, h := float64(screen.Width), float64(screen.Height)
	el := device.Element{
		Type:    n.Class,
		Label:   n.Desc,
		ID:      n.ID,
		Enabled: n.Enabled,
		Secure:  n.Password,
		Frame:   device.Rect{X: float64(x1) / w, Y: float64(y1) / h, W: float64(x2-x1) / w, H: float64(y2-y1) / h},
	}
	if el.Label == "" {
		el.Label = n.Text
	} else {
		el.Value = n.Text
	}
	return el, true
}
