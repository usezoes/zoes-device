package ios

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/mingo023/zoes-device/device"
)

var (
	_ device.Power = (*Backend)(nil)
	_ device.Maker = (*Backend)(nil)
)

func (b *Backend) Shutdown(ctx context.Context, id string) error {
	_, err := output(ctx, nil, "xcrun", "simctl", "shutdown", id)
	// Already off is what was asked for.
	if err != nil && strings.Contains(err.Error(), "current state: Shutdown") {
		return nil
	}
	return err
}

func (b *Backend) Erase(ctx context.Context, id string) (string, error) {
	if err := b.Shutdown(ctx, id); err != nil {
		return "", err
	}
	_, err := output(ctx, nil, "xcrun", "simctl", "erase", id)
	return id, err
}

// model is what Create makes: a kind of iPhone on a runtime.
type model struct{ name, kind, runtime, version string }

var plainPhone = regexp.MustCompile(`^iPhone (\d+)$`)

// newestModel reads `simctl list runtimes -j`: the newest iOS there, with the newest iPhone that isn't a Pro, Plus or
// such, or else the first it lists.
func newestModel(out []byte) (model, error) {
	var v struct {
		Runtimes []struct {
			Identifier, Version  string
			IsAvailable          bool
			SupportedDeviceTypes []struct{ Name, Identifier, ProductFamily string }
		}
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return model{}, err
	}
	var best model
	for _, r := range v.Runtimes {
		if !r.IsAvailable || !runtimeName.MatchString(r.Identifier) || best.version != "" && !newer(r.Version, best.version) {
			continue
		}
		pick, number := model{}, -1
		for _, t := range r.SupportedDeviceTypes {
			if t.ProductFamily != "iPhone" {
				continue
			}
			n := 0
			if m := plainPhone.FindStringSubmatch(t.Name); m != nil {
				n, _ = strconv.Atoi(m[1])
			}
			if n > number {
				pick, number = model{t.Name, t.Identifier, r.Identifier, r.Version}, n
			}
		}
		if pick.name != "" {
			best = pick
		}
	}
	if best.name == "" {
		return model{}, errors.New("no iOS simulator runtime is installed")
	}
	return best, nil
}

// newer compares versions such as 26.5 and 26.10.
func newer(a, b string) bool {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := range as {
		if i >= len(bs) {
			return true
		}
		x, _ := strconv.Atoi(as[i])
		y, _ := strconv.Atoi(bs[i])
		if x != y {
			return x > y
		}
	}
	return false
}

func (b *Backend) newest(ctx context.Context) (model, error) {
	out, err := output(ctx, nil, "xcrun", "simctl", "list", "runtimes", "-j")
	if err != nil {
		return model{}, err
	}
	return newestModel(out)
}

func (b *Backend) Offer(ctx context.Context) device.Offer {
	offer := device.Offer{Platform: device.IOS, Name: "iPhone"}
	if err := b.Available(ctx); err != nil {
		offer.Missing = err.Error()
		offer.Fix = "Set up iOS simulators on this machine: install Xcode with an iOS simulator runtime, and idb_companion with `brew install facebook/fb/idb-companion`."
		return offer
	}
	m, err := b.newest(ctx)
	if err != nil {
		offer.Missing, offer.Fix = err.Error(), "Install an iOS simulator runtime on this machine with `xcodebuild -downloadPlatform iOS`."
		return offer
	}
	offer.Name, offer.OS = m.name, "iOS "+m.version
	return offer
}

func (b *Backend) Create(ctx context.Context) (device.Info, error) {
	m, err := b.newest(ctx)
	if err != nil {
		return device.Info{}, err
	}
	list, err := b.List(ctx)
	if err != nil {
		return device.Info{}, err
	}
	name := unused(m.name, list)
	out, err := output(ctx, nil, "xcrun", "simctl", "create", name, m.kind, m.runtime)
	if err != nil {
		return device.Info{}, err
	}
	return device.Info{ID: strings.TrimSpace(string(out)), Name: name, Platform: device.IOS, Kind: device.Simulator, OS: "iOS " + m.version}, nil
}

// unused is name, or name with the first number no simulator has it with.
func unused(name string, list []device.Info) string {
	taken := map[string]bool{}
	for _, d := range list {
		taken[d.Name] = true
	}
	for n, try := 2, name; ; n++ {
		if !taken[try] {
			return try
		}
		try = fmt.Sprintf("%s (%d)", name, n)
	}
}
