package android

import (
	"testing"

	"github.com/mingo023/zoes-device/device"
)

const dump = `<?xml version='1.0' encoding='UTF-8' standalone='yes' ?><hierarchy rotation="0">` +
	`<node index="0" text="" resource-id="" class="android.widget.FrameLayout" content-desc="" clickable="false" enabled="true" bounds="[0,0][1000,2000]">` +
	`<node index="0" text="Wi-Fi" resource-id="android:id/title" class="android.widget.TextView" content-desc="" clickable="false" enabled="true" bounds="[100,200][600,300]"/>` +
	`<node index="1" text="" resource-id="" class="android.view.View" content-desc="" clickable="true" enabled="false" bounds="[0,500][1000,700]">` +
	`<node index="0" text="wifi" resource-id="" class="android.widget.EditText" content-desc="Search" clickable="true" enabled="true" bounds="[0,1000][500,1200]"/>` +
	`</node></node></hierarchy>` + "\nUI hierarchy dumped to: /dev/stdout"

func TestTheUIDumpFlattensToScreenFractions(t *testing.T) {
	got, err := flattenUI([]byte(dump), device.Screen{Width: 1000, Height: 2000})
	if err != nil {
		t.Fatal(err)
	}
	want := []device.Element{
		{Type: "android.widget.TextView", Label: "Wi-Fi", ID: "android:id/title", Enabled: true, Frame: device.Rect{X: .1, Y: .1, W: .5, H: .05}},
		{Type: "android.view.View", Enabled: false, Frame: device.Rect{X: 0, Y: .25, W: 1, H: .1}},
		{Type: "android.widget.EditText", Label: "Search", Value: "wifi", Enabled: true, Frame: device.Rect{X: 0, Y: .5, W: .5, H: .1}},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d elements: %+v", len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("element %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestAPasswordFieldIsSecure(t *testing.T) {
	const fields = `<hierarchy rotation="0">` +
		`<node text="" resource-id="app:id/user" class="android.widget.EditText" content-desc="" clickable="true" enabled="true" password="false" bounds="[0,0][500,100]"/>` +
		`<node text="••••" resource-id="app:id/pin" class="android.widget.EditText" content-desc="" clickable="true" enabled="true" password="true" bounds="[0,100][500,200]"/>` +
		`</hierarchy>`
	got, err := flattenUI([]byte(fields), device.Screen{Width: 1000, Height: 2000})
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if got[0].Secure || !got[1].Secure {
		t.Fatalf("secure is %v for the name and %v for the PIN", got[0].Secure, got[1].Secure)
	}
}

func TestADumpThatIsNotXMLIsAnError(t *testing.T) {
	if _, err := flattenUI([]byte("ERROR: could not get idle state."), device.Screen{Width: 1, Height: 1}); err == nil {
		t.Fatal("no error")
	}
}
