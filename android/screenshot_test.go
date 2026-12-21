package android

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os/exec"
	"testing"
	"time"

	"github.com/mingo023/zoes-device/device"
)

// rawScreen is what screencap writes for a w by h screen of one colour, with space after the format when it is 0 or
// more.
func rawScreen(w, h int, format uint32, space int, c color.NRGBA) []byte {
	raw := binary.LittleEndian.AppendUint32(nil, uint32(w))
	raw = binary.LittleEndian.AppendUint32(raw, uint32(h))
	raw = binary.LittleEndian.AppendUint32(raw, format)
	if space >= 0 {
		raw = binary.LittleEndian.AppendUint32(raw, uint32(space))
	}
	for range w * h {
		raw = append(raw, c.R, c.G, c.B, c.A)
	}
	return raw
}

func TestRawPixelsPackIntoAPNGOfTheSameScreen(t *testing.T) {
	red := color.NRGBA{R: 200, G: 30, B: 40, A: 255}
	for name, raw := range map[string][]byte{
		"with a colour space":          rawScreen(3, 2, formatRGBA, 1, red),
		"with one nobody named":        rawScreen(3, 2, formatRGBA, 0, red),
		"as before Android 9":          rawScreen(3, 2, formatRGBA, -1, red),
		"with a byte in alpha's place": rawScreen(3, 2, formatRGBX, 1, color.NRGBA{R: 200, G: 30, B: 40, A: 7}),
	} {
		shot, ok := packScreen(raw)
		if !ok {
			t.Errorf("%s: not packed", name)
			continue
		}
		img, err := png.Decode(bytes.NewReader(shot))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if img.Bounds() != image.Rect(0, 0, 3, 2) {
			t.Errorf("%s: it is %v", name, img.Bounds())
		}
		if got := color.NRGBAModel.Convert(img.At(2, 1)); got != red {
			t.Errorf("%s: a pixel is %v", name, got)
		}
	}
}

func TestWhatWouldNotBeTheSamePNGIsLeftToTheDevice(t *testing.T) {
	white := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	whole := rawScreen(3, 2, formatRGBA, 1, white)
	for name, raw := range map[string][]byte{
		"nothing":                  nil,
		"a header alone":           whole[:rawHeaderSpace],
		"pixels cut short":         whole[:len(whole)-1],
		"pixels and more":          append(bytes.Clone(whole), 0),
		"another pixel format":     rawScreen(3, 2, 4, 1, white),
		"a wide-gamut screen":      rawScreen(3, 2, formatRGBA, spaceP3, white),
		"a pixel one sees through": rawScreen(3, 2, formatRGBA, 1, color.NRGBA{R: 255, G: 255, B: 255, A: 128}),
		"no width":                 rawScreen(0, 2, formatRGBA, 1, white),
		"an error in its place":    []byte("error: device offline, and more words to pass for a header"),
	} {
		if _, ok := packScreen(raw); ok {
			t.Errorf("%s: packed", name)
		}
	}
}

// The device's own PNG is the measure: every pixel has to be the same.
func TestScreenshotHasThePixelsOfTheDevicesOwnPNG(t *testing.T) {
	d := openDevice(t)
	ctx := context.Background()
	if d.Info().Kind != device.Emulator {
		t.Skip("a phone's screenshot is its own PNG")
	}
	// The home screen has a picture behind it, which is what takes a device long to write.
	shell(t, d, "input", "keyevent", "3")
	time.Sleep(3 * time.Second)
	// The clock in the status bar is part of the picture: both are taken within the same minute.
	if s := time.Now().Second(); s > 50 {
		time.Sleep(time.Duration(61-s) * time.Second)
	}
	began := time.Now()
	shot, err := d.Screenshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	took := time.Since(began)
	began = time.Now()
	own, err := exec.Command("adb", "-s", d.Info().ID, "exec-out", "screencap", "-p").Output()
	if err != nil {
		t.Fatal(err)
	}
	old := time.Since(began)
	got, err := png.Decode(bytes.NewReader(shot))
	if err != nil {
		t.Fatal(err)
	}
	want, err := png.Decode(bytes.NewReader(own))
	if err != nil {
		t.Fatal(err)
	}
	if got.Bounds() != want.Bounds() {
		t.Fatalf("it is %v, the device's %v", got.Bounds(), want.Bounds())
	}
	differ := 0
	for y := got.Bounds().Min.Y; y < got.Bounds().Max.Y; y++ {
		for x := got.Bounds().Min.X; x < got.Bounds().Max.X; x++ {
			if color.NRGBAModel.Convert(got.At(x, y)) != color.NRGBAModel.Convert(want.At(x, y)) {
				differ++
			}
		}
	}
	if differ != 0 {
		t.Errorf("%d pixels differ", differ)
	}
	t.Logf("%d bytes in %v, the device's own %d bytes in %v", len(shot), took.Round(time.Millisecond), len(own), old.Round(time.Millisecond))
}
