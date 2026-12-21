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
