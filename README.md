# zoes-device

Shows and drives iOS simulators and Android devices from a browser, and gives agents the same devices over MCP.

- **iOS simulators** through [idb_companion](https://github.com/facebook/idb) (gRPC): H.264 from VideoToolbox, HID touch, buttons and keys, accessibility tree.
- **Android** (emulators and USB devices) through the [scrcpy](https://github.com/Genymobile/scrcpy) server: H.264 from MediaCodec, touch, keys and text over scrcpy's control socket, and for the tree a reader of our own that stays on the device (`android/reader`), with `uiautomator` where it doesn't run.
- **Adaptive stream:** the bitrate follows what the viewer's link delivers, and the picture shrinks with it so the frame rate stays at 60.
- **The page** decodes with WebCodecs, or with Media Source Extensions where WebCodecs is missing (plain http off
  loopback in Chromium). Add `?mse=1` to force the fallback.

## Needs

- **iOS**, on a Mac: Xcode, and `brew tap facebook/fb && brew install idb-companion`.
- **Android**, on macOS, Linux or Windows: `adb`, and for emulators the SDK's `emulator` with an AVD. Both are found on
  `PATH`, under `ANDROID_HOME`, or where Android Studio puts the SDK. scrcpy's server comes with this package.

## Use

```sh
go run ./cmd/zoes-device serve            # prints http://127.0.0.1:<port>/<token>/
go run ./cmd/zoes-device mcp              # MCP over stdio
go run ./cmd/zoes-device devices          # JSON list
```

Add `?device=<id>` to the page's address to open one device.

MCP tools: `device_list`, `device_screenshot`, `device_ui`, `device_tap`, `device_swipe`, `device_type`, `device_press`,
`device_key`, `device_app`, `device_settings`, `device_rotate`.

## As a library

```go
h := hub.New(&ios.Backend{Dir: "/tmp/zoes-device"}, &android.Backend{})
http.Handle("/device/", http.StripPrefix("/device", server.New(h, server.Options{})))
for _, t := range tools.Tools(h) { /* register t.Name, t.Schema, t.Run with your MCP server */ }
```

A backend implements `device.Backend`; its sessions may also implement `device.Apps`, `device.Settings`,
`device.Rotator` and `device.Keyboard`, and the page and tools show only what a session has.

## Layout

| Package | Holds |
|---|---|
| `device` | The contract every backend meets: `Backend`, `Session`, `Stream`. |
| `ios`, `android` | The two backends. |
| `hub` | Shares one session per device between viewers and tools; closes it 30s after the last one leaves. |
| `live` | One viewer's stream: bitrate control, seamless switching, frame dropping. |
| `server` | The page and its HTTP and WebSocket API. Every address is relative, so it mounts under any prefix. |
| `tools`, `mcp` | Agent tools as plain data, and a stdio MCP server for them. |
| `internal/bench` | Headless viewer that measures fps, gaps and bitrate, optionally over a throttled link. |

How it plugs into Zoes: [docs/INTEGRATION.md](docs/INTEGRATION.md). Numbers: [docs/measurements.md](docs/measurements.md).

## Wire protocol

Server → page, binary: `[flags][seq u32 BE][AVCC access unit]`, flags bit 0 = key frame.
Server → page, text: `device` (info, screen, features), `config` (codec string, base64 avcC, bitrate, scale), `stats`, `error`.
Page → server, text: `ack {seq, backlog}` every 100ms, `touch {phase, x, y}` with x and y as 0–1 fractions,
`press {button}`, `type {text}`, `key {code, down}` with a DOM `KeyboardEvent.code`, `rotate {orientation}`,
`keyframe`, `pause` and `resume` (a hidden page stops the encoder), `size {long}` with the picture's long side in
pixels as the viewer draws it (the picture is then encoded no larger; `features.size` says a server takes it).

`?bitrate=<bps>` on the stream's address picks the starting rate; the page passes the last rate it settled at, so a
slow link doesn't open frozen. Until the link first congests the rate doubles every half second. `&size=<pixels>` is
`size` for a viewer that knows as it connects.

| HTTP | |
|---|---|
| `GET api/devices` | Devices and problems per platform |
| `GET api/setup` | What each backend needs, and what is installed |
| `GET api/devices/{id}/stream` | WebSocket above |
| `GET`, `POST api/devices/{id}/screenshot` | PNG; POST saves it |
| `GET api/devices/{id}/ui` | Accessibility elements |
| `POST api/devices/{id}/input` | One input message as JSON |
| `GET api/devices/{id}/app` | Server-sent events, the app in front |
| `GET api/devices/{id}/apps/{app}/icon` | PNG |
| `GET api/devices/{id}/usage?app=&pid=` | `{cpu, memMB}` |
| `GET`, `POST api/devices/{id}/settings` | `{settings, values}`; POST `{key, value}` |

## Tests

```sh
go test ./...
ZOES_DEVICE_IOS=<udid> go test ./ios -run Simulator -v    # against a simulator
ZOES_DEVICE_ANDROID=1 go test ./android -v                # against adb's first device
```

## License

MIT. Third-party parts: [NOTICE](NOTICE).
