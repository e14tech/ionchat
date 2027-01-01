# IonChat

IonChat is a native desktop HF keyboard-to-keyboard chat and binary
file-transfer client. It talks to an [IonLink](https://github.com/e14tech/ionlink)
TNC over TCP and runs a compact framed protocol on IonLink's reliable ARQ
data stream.

The application is written in Go. The chat window uses Qt 6 through
[miqt](https://github.com/mappu/miqt). Protocol, TNC, session, and config
packages can be unit-tested without a display server. The Qt UI needs Qt 6
development files.

IonChat v0.1 is the first usable build: it can launch a bundled IonLink,
show live TNC status, and chat with the AIM / MSN-style window below.

![IonChat main window](docs/screenshots/ionchat-main.png)

## Architecture

| Package | Role |
| --- | --- |
| `cmd/ionchat` | Qt application entry point |
| `internal/proto` | Length-prefixed chat and file-transfer frames |
| `internal/tnc` | IonLink TCP client, launcher, audio list parser, and mocks |
| `internal/session` | Half-duplex turns, queues, typing, keepalive, attachments |
| `internal/config` | JSON settings in the OS user config directory |
| `internal/ui` | Qt 6 chat window and Settings dialog |
| `internal/version` | Build version helper |

IonChat uses the standard library plus `github.com/mappu/miqt`.

The wire format is specified in [SPEC.md](SPEC.md). Chat text and attachment
filenames are UTF-8, including emoji and other non-Latin scripts, and travel
unchanged on IonLink's 8-bit ARQ data stream.

## Requirements

- Go 1.22 or later
- A C++ toolchain with CGO enabled
- Qt 6.4 or later development files (`Qt6Core`, `Qt6Gui`, `Qt6Widgets`)
- `pkg-config`
- IonLink (`ionlink`), either bundled next to the IonChat binary or already running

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

Build IonLink from [e14tech/ionlink](https://github.com/e14tech/ionlink) and
place the `ionlink` binary next to `ionchat`, or install it on `PATH`.
A download bundle should ship both programs in the same directory.

Pure-Go packages can be tested without exercising the GUI:

```bash
go test -race ./internal/proto ./internal/config ./internal/tnc ./internal/session
```

The full suite, including compilation of the Qt packages, is:

```bash
gofmt -l .
go vet ./...
go test -race ./...
go build -o ionchat ./cmd/ionchat
```

Offscreen screenshots of the main window and Settings pages:

```bash
QT_QPA_PLATFORM=offscreen ./ionchat --screenshot-dir ./docs/screenshots
```

## First run

1. Start `ionchat`.
2. Open **Settings** and set **Callsign** on the Station page. Connect,
   Listen, and Send stay disabled until a callsign is set. IonChat never
   transmits without one.
3. On **Sound card**, pick the input and output devices. The lists come
   from `ionlink --list-audio`. Friendly names are shown, `Monitor of ...`
   capture entries are hidden, and the system default is marked. The
   device ID is saved behind the name.
4. On **Rig control**, choose None/VOX, XML-RPC (flrig), or Serial RTS/DTR.
   Only the fields for that choice are shown.
5. On **IonLink**, leave **Launch the bundled IonLink** checked to have
   IonChat start IonLink with the saved flags (`--call`, `--in-dev`,
   `--out-dev`, `--bw`, `--port`, `--ptt-mode`, and `--xmlrpc-url` or
   `--serial-port`). Uncheck it to attach to an IonLink that is already
   running at the given host and port.
6. Enter the other station in **Call** and click **Connect**, or turn on
   **Listen** to wait for an incoming connect.
7. Type a message and press Enter or **Send**. Shift+Enter inserts a new
   line. Use the emoji button or the paperclip to attach a file.

If the TNC port is already taken, or another IonLink is running (for
example HamMail's), IonChat shows **IonLink is already in use**.

On quit, IonChat stops a launched IonLink with SIGTERM, then Kill if
needed. On Linux the child is also placed in its own process group and
asked to exit if IonChat dies. Today's IonLink does not watch stdin.

The transcript shows the sender callsign, a timestamp, and the text.
System lines are grey italics. The view auto-scrolls unless you have
scrolled up. While the remote station is composing, a line under the
transcript reads `<CALL> is typing...`. Chat text is always UTF-8,
including emoji.

The status strip shows connection state, whose turn it is, a BUSY light
(red when busy), a TX/PTT light, SNR, GEAR, and BUFFER. GEAR `L` is shown
as `L`. The BUSY light also has an amber LISTENING state for a future
IonLink report.

**Levels & Tune** is fully laid out, including the drive-level explainer,
but the controls stay disabled with **Needs a newer IonLink**. Today's
IonLink has no drive, gain, meter, or Tune host commands.

![Settings: Rig control](docs/screenshots/ionchat-settings-rig.png)

![Settings: Levels & Tune](docs/screenshots/ionchat-settings-levels.png)

Configuration is stored at `os.UserConfigDir()/ionchat/config.json` with
mode `0600`.

## IonLink TNC

IonChat speaks the current IonLink host interface
([SPEC](https://github.com/e14tech/ionlink/blob/main/SPEC.md)):

- Command port, default `127.0.0.1:8300`: ASCII lines terminated by CR, LF, or CRLF
- Data port, default `127.0.0.1:8301`: raw ARQ payload bytes
- Handshake: `VERSION`, `MYCALL`, `BW2300` or `BW500`, `LISTEN ON`, `APPSIG ON`
- Session: `CONNECT <mycall> <dest>`, `DISCONNECT`, `ABORT`, `LISTEN ON|OFF`
- Queries: `BUFFER`, `GEAR`, `SNR`
- Telemetry: `CONNECTED`, `DISCONNECTED`, `BUSY ON|OFF`, `SNR`, `GEAR`,
  `BUFFER`, `PTT ON|OFF`

`GEAR` is parsed as an integer or as `L`. Gear L is shown as `L`.
Today's IonLink reports Gear L as integer `0`. A pending IonLink change
reports the label `L` and wire codes `0..10`, with code 4 reserved.

IonLink turn-taking is automatic. IonChat does not send `OVER` or `BREAK`;
those are not host commands on today's IonLink.

Tests run two sessions over an in-memory fabric or a TCP mock TNC. No
sound card is required.

## License

BSD-3-Clause. See [LICENSE](LICENSE).

Copyright 2026 Josh Ernzen (KE0CPH) / e14tech.
