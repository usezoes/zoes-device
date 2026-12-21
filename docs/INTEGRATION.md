# Plugging into Zoes

Nothing here is wired into Zoes yet. This is what the wiring would look like, against pocketd at `56fbbf73f`.

## The panel (desktop and iOS app)

Today pocketd's `internal/sim.Service` serves serve-sim's page under `/sim/<token>/` on its loopback listener, and
`sim.open` answers with that address (`internal/wsserver/sim.go`). The desktop panel and the iOS app load whatever
address comes back, so swapping what is served behind it changes neither client.

```go
// cmd/pocketd/serve.go, where sim.New is called today
h := hub.New(&ios.Backend{Dir: filepath.Join(home, "device")}, &android.Backend{})
srv := server.New(h, server.Options{ShotsDir: filepath.Join(home, "device", "shots")})
ws.Sim = sim.Wrap(srv) // keeps Path() and the token check; serves http.StripPrefix(Path(), srv)
```

- Every address the page uses is relative, so it works under `/sim/<token>/` as is.
- The page's screenshot button posts `{kind: 'sim.shot', path, thumb}` to `window.ipc`, as serve-sim's page did.
- `?device=<udid or serial>` opens one device; without it the page picks the booted one.
- The iOS app opens the page at `http://<tailnet host>/sim/<token>/`, which isn't a secure context. WebKit still
  exposes WebCodecs there: Safari in the iOS simulator decoded the stream over plain LAN http at 56 fps. Chromium
  doesn't, and there the page plays through Media Source Extensions instead (`mse.js`). Not run inside the Zoes
  iOS app itself yet.
- `?theme=light|dark` and `?close` work as on serve-sim's page. With no devices the page shows what each backend
  needs (`api/setup`) and posts `sim.ask`, `sim.appstore` and `sim.close` to `window.ipc`.
- Rotating an iOS simulator isn't supported yet: idb turns the simulator but its video and touches stay portrait.
- Tools and binaries come from the login shell's PATH; `ios.Backend.Companion` and `android.Backend` fall back to
  Homebrew's paths. pocketd would pass `d.LoginEnv` the same way `sim.New` does today (not built yet).

## Agent tools (MCP)

`tools.Tools(h)` (10 tools) returns plain `{Name, Description, Schema, Run}` values, which map onto pocketd's `mcp.Tool` one to one:

```go
for _, t := range tools.Tools(h) {
	list = append(list, mcp.Tool{Name: t.Name, Group: "device", Description: t.Description, Schema: t.Schema,
		Run: func(ctx context.Context, c *mcp.Call) (any, error) { return t.Run(ctx, c.Args) }})
}
```

`tools.Guarded(h, guard)` gives the same tools, and asks `guard` before each use of a device: with the id of the device
as it runs, and what the call is about to do, empty for one that only looks. A host with several agents can refuse one
while another has the device, and stop a call that is under way. `server.Options.OnInput` tells it when a viewer uses the
device.

One gap: `device_screenshot` returns a `tools.Image` (JPEG bytes), and pocketd's tools return JSON text. Either
pocketd learns MCP image content, or the wrapper saves the JPEG and returns its path, as `browser_screenshot` does.

Outside Zoes, `zoes-device mcp` serves the same tools over stdio:

```json
{ "mcpServers": { "zoes-device": { "command": "zoes-device", "args": ["mcp"] } } }
```

## Sharing a device

The page, the tools and any number of viewers share one session per device through `hub`; each viewer gets its own
stream at its own bitrate, so a phone on cellular doesn't drag the desktop's picture down.
