package android

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/mingo023/zoes-device/device"
)

var _ device.Maker = Backend{}

// avdHomes is where the emulator looks for virtual devices, the one it would make them in first.
func avdHomes() []string {
	var out []string
	add := func(dir string, rest ...string) {
		if dir == "" {
			return
		}
		if at := filepath.Join(append([]string{dir}, rest...)...); !slices.Contains(out, at) {
			out = append(out, at)
		}
	}
	home, _ := os.UserHomeDir()
	add(getenv("ANDROID_AVD_HOME"))
	add(getenv("ANDROID_USER_HOME"), "avd")
	add(getenv("ANDROID_EMULATOR_HOME"), "avd")
	add(home, ".android", "avd")
	if runtime.GOOS == "linux" {
		add(cmp.Or(getenv("XDG_CONFIG_HOME"), filepath.Join(home, ".config")), ".android", "avd")
	}
	return out
}

// avdDir is the directory avd's files are in, or "" when it has none.
func avdDir(avd string) string {
	for _, home := range avdHomes() {
		ini, err := os.ReadFile(filepath.Join(home, avd+".ini"))
		if err != nil {
			continue
		}
		dirs := []string{iniValue(string(ini), "path"), filepath.Join(home, avd+".avd")}
		for _, dir := range dirs {
			if _, err := os.Stat(filepath.Join(dir, "config.ini")); dir != "" && err == nil {
				return dir
			}
		}
	}
	return ""
}

func iniValue(ini, key string) string {
	for line := range strings.Lines(ini) {
		if k, v, ok := strings.Cut(line, "="); ok && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// sysImage is an installed system image: what a new device boots.
type sysImage struct {
	dir string // below the SDK, with a final slash, as config.ini wants it
	api int
	tag string
	abi string
}

var imageAPI = regexp.MustCompile(`^android-(\d+)`)

// images lists the phone images in the SDK at root that this machine's processor runs, the best for a new device first.
func images(root string) []sysImage {
	abi := map[string]string{"amd64": "x86_64", "arm64": "arm64-v8a"}[runtime.GOARCH]
	var out []sysImage
	found, _ := filepath.Glob(filepath.Join(root, "system-images", "*", "*", abi))
	for _, dir := range found {
		rel, err := filepath.Rel(root, dir)
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if err != nil || len(parts) != 4 {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "system.img")); err != nil {
			continue
		}
		m, tag := imageAPI.FindStringSubmatch(parts[1]), parts[2]
		// A watch, a TV or a car boots, but is no phone.
		if m == nil || tag != "default" && !strings.HasPrefix(tag, "google_apis") && !strings.HasPrefix(tag, "aosp") {
			continue
		}
		api, _ := strconv.Atoi(m[1])
		out = append(out, sysImage{dir: strings.Join(parts, "/") + "/", api: api, tag: tag, abi: abi})
	}
	slices.SortStableFunc(out, func(a, b sysImage) int { return cmp.Compare(b.api, a.api) })
	return out
}

// sdkRoot is the SDK the emulator found comes with, which is where it looks for system images.
func sdkRoot() string {
	bin := tool("emulator")
	if !filepath.IsAbs(bin) {
		return ""
	}
	if real, err := filepath.EvalSymlinks(bin); err == nil {
		bin = real
	}
	for _, root := range append([]string{filepath.Dir(filepath.Dir(bin))}, sdkRoots()...) {
		if fi, err := os.Stat(filepath.Join(root, "system-images")); root != "" && err == nil && fi.IsDir() {
			return root
		}
	}
	return filepath.Dir(filepath.Dir(bin))
}

// accelerated remembers that acceleration works: asking takes the emulator seconds.
var accelerated atomic.Bool

func checkAcceleration(ctx context.Context) bool {
	if accelerated.Load() {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ok := command(ctx, "emulator", "-accel-check").Run() == nil
	accelerated.Store(ok)
	return ok
}

const fixSDK = "Set up the Android emulator on this machine: install the Android SDK command-line tools, then with sdkmanager install `platform-tools`, `emulator` and the newest `system-images;android-*;google_apis_playstore` image for this machine's processor. Make sure ANDROID_HOME in my login shell points to that SDK."

var accelNeeds = map[string]string{
	"linux":   "my user needs access to /dev/kvm, often through the kvm group",
	"darwin":  "the emulator needs macOS's Hypervisor framework",
	"windows": "Windows Hypervisor Platform must be on in Windows Features",
}

const made = "Pixel 9"

func (Backend) Offer(ctx context.Context) device.Offer {
	offer := device.Offer{Platform: device.Android, Name: made}
	if !filepath.IsAbs(tool("emulator")) {
		offer.Missing, offer.Fix = "The Android emulator isn't installed", fixSDK
		return offer
	}
	have := images(sdkRoot())
	if len(have) == 0 {
		offer.Missing, offer.Fix = "No Android system image is installed", fixSDK
		return offer
	}
	offer.OS = release(have[0].api)
	if !checkAcceleration(ctx) {
		offer.Missing = "The emulator has no hardware acceleration here"
		offer.Fix = "The Android emulator on this machine has no hardware acceleration (`emulator -accel-check` fails). Find out why and fix it: " + accelNeeds[runtime.GOOS] + "."
	}
	return offer
}

// Create writes the AVD's files. avdmanager would, but it needs a Java that an SDK doesn't bring.
func (b Backend) Create(ctx context.Context) (device.Info, error) {
	if offer := b.Offer(ctx); offer.Missing != "" {
		return device.Info{}, errors.New(offer.Missing)
	}
	return create(avdHomes()[0], images(sdkRoot())[0])
}

func create(home string, img sysImage) (device.Info, error) {
	if err := os.MkdirAll(home, 0o755); err != nil {
		return device.Info{}, err
	}
	avd, dir := "", ""
	for n := 1; ; n++ {
		avd = avdOf(made)
		if n > 1 {
			avd = fmt.Sprintf("%s_%d", avd, n)
		}
		if avdDir(avd) != "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(home, avd+".ini")); err == nil {
			continue
		}
		// Making the directory is what takes the name, so two devices made at once can't both have it.
		dir = filepath.Join(home, avd+".avd")
		err := os.Mkdir(dir, 0o755)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrExist) {
			return device.Info{}, err
		}
	}
	arch := map[string]string{"x86_64": "x86_64", "arm64-v8a": "arm64"}[img.abi]
	play := map[bool]string{true: "yes", false: "no"}[strings.Contains(img.tag, "playstore")]
	config := strings.Join([]string{
		"avd.ini.encoding=UTF-8", "AvdId=" + avd, "avd.ini.displayname=" + avdName(avd), "PlayStore.enabled=" + play,
		"abi.type=" + img.abi, "hw.cpu.arch=" + arch, "hw.cpu.ncore=4", "hw.ramSize=2048", "vm.heapSize=256",
		"image.sysdir.1=" + img.dir, "tag.id=" + img.tag, "hw.device.manufacturer=Google", "hw.device.name=pixel_9",
		"hw.lcd.width=1080", "hw.lcd.height=2424", "hw.lcd.density=420", "hw.initialOrientation=portrait",
		"hw.keyboard=yes", "hw.mainKeys=no", "hw.gpu.enabled=yes", "hw.gpu.mode=auto", "hw.sensors.orientation=yes",
		"hw.accelerometer=yes", "disk.dataPartition.size=6G", "fastboot.forceFastBoot=yes", "",
	}, "\n")
	ini := fmt.Sprintf("avd.ini.encoding=UTF-8\npath=%s\npath.rel=avd/%s.avd\ntarget=android-%d\n", dir, avd, img.api)
	err := os.WriteFile(filepath.Join(dir, "config.ini"), []byte(config), 0o644)
	if err == nil {
		if err = os.WriteFile(filepath.Join(home, avd+".ini"), []byte(ini), 0o644); err != nil {
			os.Remove(filepath.Join(home, avd+".ini"))
		}
	}
	if err != nil {
		// Half a device left behind would keep its name from the next one.
		os.RemoveAll(dir)
		return device.Info{}, err
	}
	return device.Info{ID: avdPrefix + avd, Name: avdName(avd), Platform: device.Android, Kind: device.Emulator, OS: release(img.api)}, nil
}
