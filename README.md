# LANBridge

**One clipboard and a direct file connection between your Windows and Linux desktops.**

LANBridge discovers nearby machines over local Wi-Fi. Confirm the same six-digit code on both screens to establish trust. Paired desktops then exchange data directly over an encrypted connection, including on a hotspot without internet access.

[Try it on two desktops](#try-it-on-two-desktops) · [Build and test](#build-and-test) · [Design documents](#project-documents) · [MIT license](LICENSE)

```mermaid
flowchart LR
    W["Windows desktop"] <-->|"Pinned TLS 1.3 · clipboard and file streams"| L["Linux desktop"]
    P["Phone browser"] <-->|"QR pairing · HTTP / WebSocket"| W
```

## Current status

The desktop daemon and CLI can pair machines, sync text and PNG clipboards, and send files and folders. A folder arrives as a ZIP archive. The embedded phone companion provides live clipboard text, image downloads, file uploads with progress, and a feed of the last 25 shared items.

## Connect a phone

### Windows and Android apps

Extract the Windows ZIP and keep `LANBridge.exe` alongside its manifest. In the devices sidebar, select **Pair phone via QR**. If sharing is off, select **Start sharing and pair**, then scan the code with LANBridge on your phone. If the CLI daemon is already running, the window connects to it. The process that started the daemon handles incoming file approval.

Install the Android APK on Android 8 or later. Open **LANBridge**, tap **Pair a desktop**, choose **Scan desktop QR code**, and allow camera access, or paste the invitation URL and choose **Connect**. Both devices must be on the same trusted LAN. The **Bridge** tab holds the clipboard and file picker. **Queue** shows upload progress and cancellation, and **History** lets you find, copy, or download recent items. It remembers the paired desktop across launches until the session expires. The development APK is debug-signed.

In **Settings**, you can change the desktop name, download folder, and whether clipboard sync starts with sharing. Preferences take effect the next time sharing starts.

On Windows, browse or drop files and folders in **Transfers**. You can pause **Clipboard Sync** in the devices sidebar before copying private text. Closing the window stops a service it started.

To build the Windows ZIP, run `./apps/windows/build.ps1` in PowerShell with Go on PATH. For Android, open `apps/android` in Android Studio, or run `gradlew.bat :app:assembleDebug` there with JDK 21 and Android SDK 36. The APK is written to `app/build/outputs/apk/debug/app-debug.apk`.

### Browser companion

1. Join the desktop’s Wi-Fi or hotspot. Start `lanbridge daemon` on the desktop and run `lanbridge qr` in a second terminal.
2. Scan the code with the phone’s camera. Each invitation works once and expires after two minutes. A paired browser session lasts up to 12 hours and ends when the daemon restarts.
3. Use **Send to desktop** to update the clipboard, or **Choose files** to upload multiple files into the desktop’s download folder. Larger uploads require confirmation in the daemon terminal. While the browser shows **Live**, files shared by the desktop CLI appear under **Recent items** for download.

The browser connection uses local HTTP and WebSocket on TCP 47891 by default. Use it on a trusted network. Desktop-to-desktop connections use pinned TLS 1.3. On browsers that restrict clipboard access over HTTP, **Copy text** falls back to text selection for manual copying.

## Try it on two desktops

Build the CLI on each machine with Go 1.23 or later. On Linux, install `wl-clipboard` for Wayland or `xclip` for X11.

```sh
go build ./cmd/lanbridge
```

1. On the receiving desktop, run `./lanbridge pair listen`. On the other desktop, run `./lanbridge pair <receiver-LAN-IP>`. Type the displayed six-digit code on each desktop after comparing both screens. Pairing uses TCP port 47892.
2. Run `./lanbridge daemon` on both desktops. Leave both terminals open. The daemons discover peers via mDNS and use TCP port 47890 by default. Copy text on one desktop and paste it on the other.
3. In another terminal, run `./lanbridge send ./photo.png`. This sends to all connected trusted desktops. Files arrive in `~/Downloads/LANBridge` by default. Above the configured 50 MiB threshold, the receiving daemon prompts for approval.

On Windows PowerShell, use `.\lanbridge.exe` in place of `./lanbridge`.

| Command | What it does |
| --- | --- |
| `peers` | List discovered desktop endpoints |
| `clip pause` / `clip resume` | Pause or resume clipboard synchronization |
| `send <path> [path ...]` | Send regular files or archive folders for transfer |
| `history` | Show the last 25 events, including filenames and clipboard sizes |
| `qr` | Open the mobile companion by scanning a single-use invitation |

## Code map

| Package | Implemented functionality |
| --- | --- |
| [config](internal/config) | Platform-specific settings and atomic persistence for trusted peers |
| [discovery](internal/discovery) | IPv4 mDNS discovery, peer registry, and LAN address filtering |
| [protocol](internal/protocol) | A 13-byte frame header, stream IDs, and a 1 MiB payload limit |
| [crypto](internal/crypto) | Persistent Ed25519 device identities and pinned TLS 1.3 connections |
| [pairing](internal/pairing) | Six-digit desktop pairing with confirmation on both devices and single-use browser pairing tokens that expire after 120 seconds |
| [transport](internal/transport) | Multiplexed connections, priority for control traffic, heartbeat checks, and reconnect backoff |
| [clipboard](internal/clipboard) | Text and PNG synchronization, bounded fragments, and remote echo suppression |
| [transfer](internal/transfer) | 256 KiB chunks, CRC32 validation, final SHA-256 verification, and collision-safe downloads |
| [bridge](internal/bridge) · [ipc](internal/ipc) · [history](internal/history) | Daemon orchestration, local CLI control, and in-memory event history |
| [web](internal/web) | Embedded browser UI, signed session cookies, live updates, streaming uploads, and item downloads |

## Build and test

From the repository root, use Go 1.23 or newer to compile the packages and run the tests.

```sh
go build ./...
go test ./...
```

The transport integration test uses local TCP sockets to pair two temporary device identities and exchange concurrent streams. To run it with race detection, use a race-enabled Go toolchain with cgo and a compatible C compiler.

```sh
go test -race -run TestPairAndMultiplex -v ./internal/transport
```

Live mDNS testing requires a multicast-capable LAN. In PowerShell, enable it for a full run with

```powershell
$env:LANBRIDGE_TEST_MDNS = '1'
go test -race -count=1 ./...
```

The full suite includes a 100 MiB random-file transfer over loopback TLS and a two-daemon test with isolated clipboard backends. Use `go test -short ./...` to skip the large-file check.

With multicast testing enabled, set `LANBRIDGE_TEST_BROWSER` to a Node executable with Playwright available and `LANBRIDGE_CHROMIUM` to a Chromium executable to run the mobile browser leg of the two-daemon test.

## Package desktop binaries

From PowerShell, run `./scripts/package.ps1` to create CGO-disabled Windows amd64, Linux amd64, and Linux arm64 executables plus `SHA256SUMS` in `dist/`. The web assets are embedded in each executable. On Linux, make the downloaded binary executable with `chmod +x` and install the clipboard utility for your desktop session.

## Project documents

- [Requirements](docs/design/requirements.md.docx)
- [Architecture](docs/design/architecture.md.docx)
- [Protocol and module design](docs/design/design.md.docx)
- [Milestone roadmap](docs/design/tasks.md.docx)

## Release previews

Push a new version tag such as `v0.1.0-preview.1` to test the Go service and build both apps on Windows. The workflow creates a draft GitHub Release with the Windows ZIP, a debug-signed Android APK and SHA-256 checksums. A repository maintainer can review the draft before publication. Android preview builds use a temporary debug signing key and may require uninstalling a previous preview before installation.

The website source lives in `website/`. Its local download copies and the build output in `dist/` are ignored by Git.
