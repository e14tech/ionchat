# ionchat

ionchat is a cross-platform native desktop HF keyboard-to-keyboard chat and
binary file-transfer client. It talks to an [IonLink](https://github.com/e14tech/ionlink)
TNC over TCP and runs a compact framed protocol on IonLink's reliable ARQ
data stream.

The application is written in Go. The chat window uses Qt 6 through
[miqt](https://github.com/mappu/miqt). Protocol, TNC, session, and config
packages can be unit-tested without a display server. The Qt UI needs Qt 6
development files.

## Architecture

| Package | Role |
| --- | --- |
| `cmd/ionchat` | Qt application entry point |
| `internal/proto` | Length-prefixed chat and file-transfer frames |
| `internal/tnc` | IonLink TCP client, in-memory fabric, and TCP mock TNC |
| `internal/session` | Half-duplex turns, queues, typing, keepalive, attachments |
| `internal/config` | JSON settings in the OS user config directory |
| `internal/ui` | Qt 6 chat window and Settings dialog |
| `internal/version` | Build version helper |

ionchat uses the standard library plus `github.com/mappu/miqt`.

The wire format is specified in [SPEC.md](SPEC.md). Chat text and attachment
filenames are UTF-8, including emoji and other non-Latin scripts, and travel
unchanged on IonLink's 8-bit ARQ data stream.

## Requirements

- Go 1.22 or later
- A C++ toolchain with CGO enabled
- Qt 6.4 or later development files (`Qt6Core`, `Qt6Gui`, `Qt6Widgets`)
- `pkg-config`
- A running IonLink TNC on command port `8300` and data port `8301`

## Build

Debian / Ubuntu:

```bash
sudo apt install golang-go qt6-base-dev pkg-config build-essential
go build -ldflags "-s -w" -o ionchat ./cmd/ionchat
```

Or:

```bash
make
```

The first miqt build compiles the Qt bindings and can take several minutes.
Later builds are much faster.

Pure-Go packages can be tested without exercising the GUI:

```bash
go test -race ./internal/proto ./internal/config ./internal/tnc ./internal/session
```

The full suite, including compilation of the Qt packages, is:

```bash
gofmt -l .
go vet ./...
go test -race ./...
```

## First run

1. Start IonLink (`ionlink --call YOURCALL --port 8300`).
2. Start `ionchat`.
3. Open **Settings** and enter **My Callsign**, TNC host/ports, keepalive
   interval, downloads folder, and TX encoding (`Unicode (UTF-8)` or
   `ASCII`). The same encoding selector is on the main toolbar.
4. Enter the remote callsign and click **Connect**. Leave the remote
   callsign blank to attach to the TNC and wait for an incoming connect.
5. Type a message and click **Send**, or **Attach File...** to queue a
   binary transfer.
6. Use **Over** to yield the turn and **Break** to request it.

The transcript shows timestamped messages, system/RF events, and inline
attachment cards with **Open** and **Save**. While the remote station is
composing, a status line reads `<CALL> is typing...`.

TX encoding defaults to Unicode (UTF-8). Switch the toolbar selector to
ASCII when HF conditions are rough: outgoing chat is folded to 7-bit
printable ASCII, with leftover non-ASCII runes replaced by `?`. Incoming
messages are always decoded as UTF-8, so ASCII and emoji from the peer
both display correctly.

Configuration is stored at `os.UserConfigDir()/ionchat/config.json` with
mode `0600`.

## IonLink TNC

ionchat speaks the IonLink v0.5 host interface:

- Command port, default `127.0.0.1:8300`: ASCII lines terminated by CR, LF, or CRLF
- Data port, default `127.0.0.1:8301`: raw ARQ payload bytes
- Handshake: `VERSION`, `MYCALL`, `BW2300`, `LISTEN ON`
- Session: `CONNECT <mycall> <dest>`, `DISCONNECT`
- Turn hooks: `OVER` and `BREAK` when the TNC accepts them. IonLink v0.5
  also passes the ISS/IRS token automatically when the TX queue drains or
  IRS has queued data; unknown `OVER`/`BREAK` replies are ignored.
- Telemetry: `CONNECTED`, `DISCONNECTED`, `SNR`, `GEAR`, `BUFFER`, `PTT`,
  and `ISS`/`IRS`/`STATE` lines when present

Tests run two sessions over an in-memory fabric or a TCP mock TNC. No
sound card is required.

## License

BSD-3-Clause. See [LICENSE](LICENSE).

Copyright 2026 Josh Ernzen (KE0CPH) / e14tech.
