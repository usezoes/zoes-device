package android

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/png"

	"github.com/mingo023/zoes-device/device"
)

// Screenshot is the device's own PNG, but for an emulator: one hands its pixels over faster than it writes a PNG of a
// screen full of pictures, so they are packed here. A phone's go through a cable, where the PNG is the less to carry.
// A screen whose pixels aren't the plain kind comes as the emulator's own PNG too.
func (s *session) Screenshot(ctx context.Context) ([]byte, error) {
	if s.info.Kind == device.Emulator {
		raw, err := adb(ctx, "-s", s.info.ID, "exec-out", "screencap")
		if err != nil && ctx.Err() != nil {
			return nil, err
		}
		if shot, ok := packScreen(raw); err == nil && ok {
			return shot, nil
		}
	}
	return adb(ctx, "-s", s.info.ID, "exec-out", "screencap", "-p")
}

const (
	// What screencap writes before the pixels: width, height and format, and since Android 9 the colour space.
	rawHeader, rawHeaderSpace = 12, 16
	formatRGBA, formatRGBX    = 1, 2
	// spaceP3 is a wide-gamut screen, whose PNG carries a colour profile only the device writes.
	spaceP3 = 2
)

// packScreen turns screencap's raw output into the PNG `screencap -p` gives, pixel for pixel. It says no to what it
// can't pack as that: other pixel formats, a wide-gamut screen, pixels that aren't opaque, or output cut short.
func packScreen(raw []byte) ([]byte, bool) {
	if len(raw) < rawHeaderSpace {
		return nil, false
	}
	w, h, format := int(binary.LittleEndian.Uint32(raw)), int(binary.LittleEndian.Uint32(raw[4:])), binary.LittleEndian.Uint32(raw[8:])
	if w <= 0 || h <= 0 || w > 1<<15 || h > 1<<15 || format != formatRGBA && format != formatRGBX {
		return nil, false
	}
	var pix []byte
	switch len(raw) - 4*w*h {
	case rawHeaderSpace:
		if binary.LittleEndian.Uint32(raw[12:]) == spaceP3 {
			return nil, false
		}
		pix = raw[rawHeaderSpace:]
	case rawHeader:
		pix = raw[rawHeader:]
	default:
		return nil, false
	}
	for i := 3; i < len(pix); i += 4 {
		if format == formatRGBX {
			pix[i] = 0xff
		} else if pix[i] != 0xff {
			return nil, false
		}
	}
	var out bytes.Buffer
	out.Grow(len(pix) / 6)
	if err := png.Encode(&out, &image.NRGBA{Pix: pix, Stride: 4 * w, Rect: image.Rect(0, 0, w, h)}); err != nil {
		return nil, false
	}
	return out.Bytes(), true
}
