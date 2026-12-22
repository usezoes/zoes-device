# Measurements

M-series Mac, iPhone 17 simulator (1206×2622, iOS 26.5), Settings scrolling. Measured with `internal/bench`, a viewer
that acks like the page does; `-kbps` throttles its reads to model a slow link. Gaps are between frames received after
the first 2s.

## What the encoder needs per pixel

idb's VideoToolbox encoder drops frames to meet a low bitrate at full size. Pairs held at 60 fps while scrolling:

| Bitrate | Scale | fps |
|---|---|---|
| 4M | 1.0 | 60 |
| 3M | 0.75 | 60 |
| 1.5M | 0.5 | 60 |
| 1M | 0.4 | 60 |
| 0.7M | 0.33 | 60 |
| 0.5M | 0.25 | 60 |
| 2M | 1.0 | 18 |
| 1M | 1.0 | 13 |
| 1M | 0.5 | 42 |
| 0.3M | 0.25 | 36 |

So `live.Fit` sizes the picture as `sqrt(bitrate / (0.03 · pixels · 60))`, between 0.15 and 1. At the 0.5M minimum
an iPhone's picture stays at 0.25; only an encoder that overshoots (asked for less) goes smaller.

## End to end, iOS

| Link | Settles at | fps | Delay | Gaps p99 / max | Key frames in 20–25s |
|---|---|---|---|---|---|
| Uncapped | 8.8M, scale 1.0 | 60 | ~95ms | 27 / 67ms | 13 |
| 1.5 Mbps (3 runs) | 0.5–1.2M, 0.25–0.45 | 60 | ~100–130ms | 38–48 / 84–145ms | 13–16 |
| 0.8 Mbps (3 runs) | 0.5M, 0.25 | 60 | ~105ms | 38–47 / 128–145ms | 14 |

The first 1–2s run below 60 fps while the stream backs off from its 4M start.

A Mac 150ms away, on a link that carries 20 Mbps: judging each window by its slowest frame settled at the 0.5M floor,
0.25, since a key frame or a packet sent again takes a few trips. Judging it congested only when its quickest frame is
late too: 0.8–1.6M, 0.35–0.5 (2 runs of 30s). The same runs near it: 9.7 → 10M uncapped, 0.9 → 1.0M at 1.5 Mbps,
0.5 → 0.7M at 0.8 Mbps.

Page in headless Chrome, uncapped: WebCodecs decoded 61 fps at 5.2M / 0.95.

## Android

Emulator (Pixel 9, Android 16). Its only H.264 encoder is the software `c2.android.avc.encoder`; a real device uses
its hardware one.

- **Headless with `-gpu auto`** picks lavapipe and SwANGLE (software rendering). Settings drew ~40 fps, scrcpy's own
  client showed ≤14 fps, and the stream ~15 fps.
- **Headless with `-gpu host`** (Apple M3 Pro): Settings draws at 60 fps (`gfxinfo` p50 17ms, 0.5% janky).

| Link (`-gpu host`) | Settles at (asked) | fps | Delay | Notes |
|---|---|---|---|---|
| Uncapped | 4.3M asked, ~7–11 Mbps sent, scale 0.95 | 52–59 | ~93ms | capped at 2M (scale ~0.55) it was 41–69, so not just picture size; cause untested |
| 1.5 Mbps (3 runs) | 0.13–0.14M asked, ~0.7–0.9 Mbps sent, scale 0.25 | 59–61; 51–59; one run fell to 4–16 for ~10s | ~110ms | learning the overshoot takes the first ~10s |
| 0.8 Mbps, floor 0.25 | 0.12M asked, scale 0.25 | 17–50 | 0.4–1s | below this encoder's floor (~0.75 Mbps at 60 fps at 0.25) |
| 0.8 Mbps, floor 0.15 (2 runs) | 0.17M asked, scale 0.15 | 48–64 after 15–20s | ~110–370ms | settles slowly and swings |
| 1.5 Mbps, floor 0.15 (2 runs) | 0.12–0.14M asked, scale 0.15 | 58–67 after ~15s | ~105–400ms | overshoot pushes it to the smallest picture |

Same emulator, same on-device scrolling (`input swipe` in a loop on the device), 20s: scrcpy's own client
(`--print-fps`, its defaults: 8 Mbps, full size) showed 14–69 fps, mostly 20–55. zoes-device uncapped showed 23–61. So
this emulator can't feed 60 fps steadily to scrcpy either; zoes-device is on par with scrcpy itself.

The software encoder sends 2.6× a low target (1.3 Mbps when asked for 0.5M) and ignores constant-bitrate mode. The
viewer now measures what a stream really sends against what it asked for (`live.Overshoot`) and asks for that much
less. What it learned is kept while the screen is still: scrolling, an 8s pause, then scrolling again, the stream came
back at 53 fps and 98ms delay at once. 60 fps on Android over a slow link still needs a real device's hardware encoder
to confirm.

### A picture no larger than it is drawn

M3 Pro, the same emulator with `-gpu host`, Settings scrolling, a viewer on loopback that starts at the 10M ceiling as
Zoes' desktop does. The machine was busy with other work throughout (load 9–15 on 11 cores), so the two sides took
turns: six runs of 25s each, the median with the range in brackets.

| | Before, full size | Now, drawn 1032 px long (scale 0.45) |
|---|---|---|
| fps | 50 (44–57) | 58 (48–59) |
| Gap between frames, p99 | 270ms (69–402) | 35ms (30–102) |
| Frames over 50ms after the one before | 33 (15–38) | 4 (2–32) |
| `mediaswcodec` in the guest, of one core | 166% (140–176) | 47% (44–67) |

Three things were wrong, in the order they were found:

- **A stream every few seconds.** The software encoder's rate swings with what is on the screen, `live.Overshoot`
  followed it, and each move of more than 15% opened a new stream: six in 30s on a link that was never congested.
  Overshoot is now followed only below the ceiling, where the link is what limits the stream.
- **The picture stood still for each one.** Opening a stream took 0.35–1.0s and closing the old one 0.4–0.55s, both
  on the goroutine that forwards frames. Both now happen off it.
- **Every pixel of the screen was encoded.** The encoder is what limits a full-size stream: it takes 1.4–1.8 of the
  guest's 4 cores, and what is left draws the screen late. A viewer now says how long it draws the picture (`size`,
  or `&size=` as it connects) and the picture is encoded no larger. At the desktop canvas's default zoom that is
  0.45 of the screen, a fifth of the pixels.

The first two alone, still at full size, made no difference to the frame rate that could be measured: over eleven
runs a side in two rounds the median was 30 fps against 27. In the round of six that kept the gaps (load 12–18), p99
was 184ms (94–386) against 357ms (136–520), with the encoder at 167% of a core either way. A full-size stream is still
the encoder's to limit, and a loaded host shows it: at load 14–33, five runs a side, it ran at 17–42 fps before and
3–45 now, two of those five nearly still, while the sized one held 35–55.

Asking for fewer bits at the smaller size changed little (10M, 4M and 2M ceilings, three runs each: the encoder at
47%, 45% and 39% of a core on the calm run of each, inside the spread between runs), so the ceiling is left alone.

A link capped at 1.5 Mbps, three runs of 30s a side from a viewer that gives no size, settles where it did, at
0.12–0.25M asked and scale 0.15–0.2: 41–53 fps before and 38–59 now, with a p99 gap of 203–531ms before and 51–149ms
now.

The largest gap in a run is the bench's own, since the screen is still until the scroll starts 2s in.

### Reading the screen

Linux, Pixel 9 emulator (Android 16, 1080×2424), through `GET api/devices/{id}/ui` and `screenshot`.

| | `uiautomator dump`, `screencap -p` | Now |
|---|---|---|
| A read after another, the screen still | 2.0–2.2s | 26–31ms |
| A read after 12s with none | 2.0s | 1.1–1.2s |
| Screenshot of the home screen, a picture behind it | 0.47–0.49s | 0.22–0.26s |
| Screenshot of Settings, flat colour | 0.15–0.17s | 0.15–0.18s |

`uiautomator dump` starts a process and connects to the screen for each read, and a new connection watches the screen
for a second to know it is idle. `android/reader` stays connected for 10s after a read, so it knows when the screen
last changed. Android gives the screen to one such connection at a time: while the reader stays, another tool's
`uiautomator` or an instrumented test asking for `UiAutomation` is refused, as it was for the two seconds of each
`uiautomator dump`. Each read starts the 10s again, so something that reads more often than that, as a recording
does, keeps the screen from those tools for as long as it goes on. What it writes was compared with `uiautomator`'s on
eight screens, one on its side: the same nodes and attributes, but for `hint`, `drawing-order` and `NAF`, which nothing
here reads. Tried on Android 16 only. Where the reader doesn't start, the read is `uiautomator`'s; after two such reads
in a row a session leaves the reader alone for a minute, says why in the log, and then tries it again.

`android/reader/reader.jar` is built by `android/reader/build.sh` with the JDK, platform and build tools it names,
which give the same bytes each time. `reader.sha256` has the hashes of the source and of the jar, and a test fails
when either file is not the one named there.

The emulator hands over its pixels in ~0.12s whatever is on the screen, and packing them takes ~0.09s here; its own PNG
takes as long as the picture is hard to pack. A phone's pixels would cross a cable, so its screenshot is still its own.

With `hw.gpu.mode=host` in the AVD and the session's display, the same emulator on Linux (Intel and NVIDIA RTX 5070)
draws Settings at `gfxinfo` p50 18ms, p90 19ms, 1.7% janky (legacy), against p50 22ms, p90 30ms, 41% left to choose:
it picks lavapipe and SwANGLE there with a display too, saying the GPU's drivers may have a bug.

## Browsers

| Host | WebCodecs | Plays via | Result |
|---|---|---|---|
| Chrome, `http://127.0.0.1` | yes | WebCodecs | 61 fps |
| Chrome, `http://<LAN IP>` | no (not a secure context) | MSE fallback | 55–60 fps, ~35ms buffered |
| WKWebView on macOS, loopback and LAN http | yes | WebCodecs | plays; fps not measured* |
| WKWebView on macOS, `?mse=1` | — | MSE (ManagedMediaSource) | plays, ~20ms buffered; fps not measured* |
| Safari in the iOS 26.5 simulator, LAN http | yes | WebCodecs | 56 fps shown, 90ms delay (Android stream) |
| Same, `?mse=1` | — | MSE | 43 fps shown, 100ms delay |

\* The harness page reported `visibilityState: hidden`, probably because the Mac's display was asleep, and WebKit
throttled it to 8–47 fps.

The MSE fallback's fMP4 was also checked offline: 120 real frames muxed by `mse.js` decode cleanly in ffmpeg.

## Fixed along the way

- **Streams left running.** Cancelling idb's `video_stream` call doesn't stop its encoder, so every bitrate switch
  left one running and the rest lost frames: ~40 fps at 8.8M. `Close` now sends `Stop` first. After: 60 fps.
- **Encoder overshoot.** See Android above.
- **Key-frame storm on slow links.** Each dropped frame asked for a fresh stream, so on 0.8 Mbps nearly every frame
  was a key frame (427 in 25s) and delay grew past 5s. Now a lagging viewer drops delta frames until the next key frame
  the stream makes anyway, and asks for one key frame once it has caught up. After: 14 key frames, ~105ms delay.
