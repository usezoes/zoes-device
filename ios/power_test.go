package ios

import (
	"testing"

	"github.com/mingo023/zoes-device/device"
)

func TestANewSimulatorIsThePlainIPhoneOfTheNewestInstalledIOS(t *testing.T) {
	m, err := newestModel([]byte(`{"runtimes":[
		{"identifier":"com.apple.CoreSimulator.SimRuntime.iOS-26-5","version":"26.5","isAvailable":true,"supportedDeviceTypes":[
			{"name":"iPhone 17 Pro","identifier":"t.iPhone-17-Pro","productFamily":"iPhone"},
			{"name":"iPhone 17","identifier":"t.iPhone-17","productFamily":"iPhone"},
			{"name":"iPhone 16","identifier":"t.iPhone-16","productFamily":"iPhone"},
			{"name":"iPad Air","identifier":"t.iPad","productFamily":"iPad"}]},
		{"identifier":"com.apple.CoreSimulator.SimRuntime.iOS-26-10","version":"26.10","isAvailable":false,"supportedDeviceTypes":[
			{"name":"iPhone 18","identifier":"t.iPhone-18","productFamily":"iPhone"}]},
		{"identifier":"com.apple.CoreSimulator.SimRuntime.iOS-18-6","version":"18.6","isAvailable":true,"supportedDeviceTypes":[
			{"name":"iPhone 16","identifier":"t.iPhone-16","productFamily":"iPhone"}]},
		{"identifier":"com.apple.CoreSimulator.SimRuntime.watchOS-26-5","version":"26.5","isAvailable":true,"supportedDeviceTypes":[]}]}`))
	want := model{"iPhone 17", "t.iPhone-17", "com.apple.CoreSimulator.SimRuntime.iOS-26-5", "26.5"}
	if err != nil || m != want {
		t.Fatalf("got %+v, %v", m, err)
	}
	if _, err := newestModel([]byte(`{"runtimes":[]}`)); err == nil {
		t.Fatal("no runtime is no reason to fail")
	}
}

func TestVersionsCompareByNumber(t *testing.T) {
	if !newer("26.10", "26.5") || newer("26.5", "26.10") || newer("26.5", "26.5") || !newer("26.5.1", "26.5") {
		t.Fatal("compared as text")
	}
}

func TestASecondSimulatorOfAKindGetsItsOwnName(t *testing.T) {
	list := []device.Info{{Name: "iPhone 17"}, {Name: "iPhone 17 (2)"}}
	if got := unused("iPhone 17", list); got != "iPhone 17 (3)" {
		t.Fatal(got)
	}
	if got := unused("iPhone 17", nil); got != "iPhone 17" {
		t.Fatal(got)
	}
}
