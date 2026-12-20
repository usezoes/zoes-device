package ios

import (
	"reflect"
	"testing"

	"github.com/mingo023/zoes-device/device"
)

func TestOnlyAppsSomeoneInstalledAreListed(t *testing.T) {
	list, err := parseListApps([]byte(`{
		"dev.zoes.shop": {"ApplicationType": "User", "CFBundleDisplayName": "Shop", "CFBundleShortVersionString": "1.2"},
		"com.acme.mail": {"ApplicationType": "User", "CFBundleName": "mail"},
		"com.apple.Maps": {"ApplicationType": "System", "CFBundleName": "Maps"}}`))
	if err != nil {
		t.Fatal(err)
	}
	got := usersApps(list, processes{apps: map[int]string{77: "dev.zoes.shop", 78: "com.apple.Maps"}})
	want := []device.App{{ID: "com.acme.mail", Name: "mail"}, {ID: "dev.zoes.shop", Name: "Shop", Version: "1.2", PID: 77}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestASimctlFailureIsItsReasonWithoutItsCodes(t *testing.T) {
	said := "exit status 4: An error was encountered processing the command (domain=FBSOpenApplicationServiceErrorDomain, code=4):\nSimulator device failed to launch no.such.\nUnderlying error (domain=FBSOpenApplicationServiceErrorDomain, code=4):\n\tThe request to open \"no.such\" failed."
	if got := whyNot(said); got != `The request to open "no.such" failed.` {
		t.Fatalf("got %q", got)
	}
	if got := whyNot("exit status 1"); got != "exit status 1" {
		t.Fatalf("got %q", got)
	}
}
