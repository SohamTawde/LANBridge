# LANBridge

LANBridge is a Go project for sharing clipboard content and files between Windows and Linux devices on the same local network. The planned mobile companion will let a phone join from its browser by scanning a QR code.

## Current status

Milestones 1 and 2 provide the Go packages for discovery, pairing, and transport. The project is currently exercised through tests. The daemon, clipboard integration, file transfer workflow, and browser UI are still in development.

| Package | Implemented functionality |
| --- | --- |
| [config](internal/config) | Platform-specific settings and atomic persistence for trusted peers |
| [discovery](internal/discovery) | IPv4 mDNS discovery, peer registry, and LAN address filtering |
| [protocol](internal/protocol) | A 13-byte frame header, stream IDs, and a 1 MiB payload limit |
| [crypto](internal/crypto) | Persistent Ed25519 device identities and pinned TLS 1.3 connections |
| [pairing](internal/pairing) | Six-digit desktop pairing with confirmation on both devices and single-use browser pairing tokens that expire after 120 seconds |
| [transport](internal/transport) | Multiplexed connections, priority for control traffic, heartbeat checks, and reconnect backoff |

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

## Project documents

- [Requirements](requirements.md.docx)
- [Architecture](architecture.md.docx)
- [Protocol and module design](design.md.docx)
- [Milestone roadmap](tasks.md.docx)
