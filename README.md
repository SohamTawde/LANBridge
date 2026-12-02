# LANBridge

**One clipboard and a direct file connection between your Windows and Linux desktops.**

LANBridge discovers nearby machines over local Wi-Fi. Confirm the same six-digit code on both screens to establish trust. Paired desktops then exchange data directly over an encrypted connection, including on a hotspot without internet access.

[Try it on two desktops](#try-it-on-two-desktops) · [Build and test](#build-and-test) · [Design documents](#project-documents) · [MIT license](LICENSE)

```mermaid
flowchart LR
    W["Windows desktop"] <-->|"Pinned TLS 1.3 · clipboard and file streams"| L["Linux desktop"]
    P["Phone browser"] -. "Planned QR pairing" .-> W
```

## Current status

The desktop daemon and CLI can pair machines, sync text and PNG clipboards, and send files and folders. A folder arrives as a ZIP archive. The phone web companion is planned for Milestone 4. The `qr` command generates an invitation, but its browser endpoint is still in development.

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

## Project documents

- [Requirements](requirements.md.docx)
- [Architecture](architecture.md.docx)
- [Protocol and module design](design.md.docx)
- [Milestone roadmap](tasks.md.docx)
