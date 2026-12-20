# ionchat Protocol Specification

ionchat carries keyboard chat and binary attachments over an IonLink ARQ
session. IonLink already provides a reliable, ordered byte stream on its
TCP data port. ionchat adds a compact length-prefixed frame format on that
stream so both stations can distinguish text, presence, files, and idle
heartbeats.

This document specifies the ionchat application protocol and the IonLink
host commands ionchat uses. The IonLink on-air modem format is specified
by IonLink itself.

## 1. Transport

| Port | Default | Role |
| --- | --- | --- |
| Command | `127.0.0.1:8300` | ASCII TNC commands and telemetry |
| Data | `127.0.0.1:8301` | Reliable ARQ payload bytes |

Command lines are terminated by CR, LF, or CRLF. Data-port bytes are the
ionchat frame stream with no extra escaping.

ionchat handshake after opening both ports:

1. `VERSION`
2. `MYCALL <call>`
3. `BW2300` (or `BW500` if configured)
4. `LISTEN ON`

An outgoing session sends `CONNECT <mycall> <dest>`. A bare destination
callsign in the UI is expanded to that two-callsign form. `DISCONNECT`
tears the RF session down. The ARQ link stays up while idle keepalives
continue; it closes when the operator clicks **Disconnect** or the RF
path drops.

### Turn taking

IonLink is half-duplex. The calling station becomes ISS; the answering
station becomes IRS. Only ISS host payload is sent on the air immediately.
IRS host payload is queued until the token moves.

ionchat exposes **Over** (ISS yields) and **Break** (IRS requests the
turn). It sends `OVER` and `BREAK` on the command port when the TNC
accepts those commands. IonLink v0.5 also:

- sends OVER automatically when the ISS TX queue drains
- sends BREAK automatically when IRS has queued data after decoding an ISS frame

If the TNC replies `ERR UNKNOWN` to `OVER` or `BREAK`, ionchat treats that
as success and relies on the modem's automatic token passing.

Telemetry lines ionchat understands:

```
CONNECTED <call>
DISCONNECTED
SNR <dB>
GEAR <0..8>     Gear L is reported as 0
BUFFER <n>
PTT ON|OFF
ISS
IRS
STATE ISS|IRS|DISC|CALLING|CONNECTED
TURN ISS|IRS
```

Unknown future telemetry lines are ignored.

## 2. Frame format

Every frame is big-endian and self-delimiting:

| Offset | Size | Field |
| --- | --- | --- |
| 0 | 2 | Magic `0x49 0x43` (`IC`) |
| 2 | 1 | Version `1` |
| 3 | 1 | Type |
| 4 | 4 | Payload length `N`, `N ≤ 65536` |
| 8 | N | Payload |
| 8+N | 4 | CRC-32/ISO-HDLC of bytes `[0, 8+N)` |

A decoder must accept arbitrary TCP read sizes, including one byte at a
time. A bad magic, version, length, or CRC is a session error.

### Types

| Type | Value | Payload |
| --- | --- | --- |
| `TEXT` | `0x01` | Chat message |
| `TYPING` | `0x02` | Empty. Presence ping. |
| `IDLE` | `0x03` | Empty. Clears the remote typing indicator. |
| `FILE_START` | `0x04` | Transfer metadata |
| `FILE_CHUNK` | `0x05` | Binary slice |
| `FILE_END` | `0x06` | Transfer complete + SHA-256 |
| `FILE_ACK` | `0x07` | Verification status |
| `KEEPALIVE` | `0x08` | Empty. Idle heartbeat. |

`TYPING`, `IDLE`, and `KEEPALIVE` have a zero-length payload. The type
byte is the ping.

## 3. TEXT

| Offset | Size | Field |
| --- | --- | --- |
| 0 | 16 | Message ID |
| 16 | 8 | Unix timestamp, milliseconds |
| 24 | 2 | UTF-8 byte length `L`, `L ≤ 4096` |
| 26 | L | UTF-8 message body |

`TEXT` payloads are UTF-8 encoded. The body may contain the full Unicode
repertoire, including non-Latin scripts and emoji such as
`73 de KE0CPH 📻⚡😂👨‍👩‍👧‍👦`. IonLink's ARQ data stream is 8-bit clean, so
ionchat copies those UTF-8 bytes unchanged. Implementations must not strip
non-ASCII characters.

`L` is a byte count, not a rune count. A sender that must split or truncate
a chat body to fit `MaxText` (4096 bytes) shall cut only on UTF-8 rune
boundaries. A multi-byte character or ZWJ emoji sequence element must never
be cut in half.

A receiver shall always auto-decode the body as UTF-8. That accepts both
7-bit ASCII and multi-byte UTF-8, including emoji, with no separate wire
flag. Invalid sequences are replaced with U+FFFD. Decoding must not panic.

### TX encoding

The operator may select the local **TX** encoding. The setting is stored as
`text_encoding` in the JSON config: `"utf8"` (default) or `"ascii"`. It
affects only outgoing `TEXT` frames.

- `"utf8"`: the sanitised UTF-8 body is sent unchanged, including Unicode
  and emoji.
- `"ascii"`: the body is converted to clean 7-bit printable ASCII before
  transmit:
  1. Invalid UTF-8 is replaced with U+FFFD.
  2. Common typographic characters are folded: `‘’‚‛` → `'`, `“”„‟` → `"`,
     `–—―−` → `-`, `…` → `...`, and U+00A0 → space.
  3. Every remaining rune outside printable ASCII (`0x20`–`0x7E`) is
     replaced with `?`. That includes emoji, non-Latin scripts, and
     control characters.

RX decoding does not depend on the local TX setting. A station transmitting
ASCII still displays incoming UTF-8 and emoji from the peer.

## 4. TYPING / IDLE

While the local station holds ISS and the compose field is non-empty,
ionchat sends `TYPING` at most once every 9 seconds (the design window is
8–10 seconds). Further keystrokes inside that window do not go on the
air.

The receiving IRS shows `"<CALL> is typing..."`. The indicator clears
immediately on `IDLE`, on a completed `TEXT`, or automatically after 12
seconds with no further `TYPING` ping.

`TYPING` is not sent while IRS. That keeps presence traffic off the air
until the local station holds the token.

## 5. File transfer

Default chunk size is 1024 bytes.

### FILE_START

| Offset | Size | Field |
| --- | --- | --- |
| 0 | 16 | Transfer ID |
| 16 | 8 | Total size in bytes |
| 24 | 32 | SHA-256 of the complete file |
| 56 | 2 | Filename length `L`, `1 ≤ L ≤ 255` |
| 58 | L | UTF-8 filename |

`FILE` filenames are UTF-8 encoded and may contain full Unicode, including
emoji. `L` is a byte count. If a name must be shortened to 255 bytes, the
cut is made on a UTF-8 rune boundary.

The receiver stores the file under the configured downloads folder after
sanitising the basename. Invalid UTF-8 in a received name is replaced with
U+FFFD before the file is created.

### FILE_CHUNK

| Offset | Size | Field |
| --- | --- | --- |
| 0 | 16 | Transfer ID |
| 16 | 8 | Byte offset |
| 24 | 4 | Sequence number, starting at 0 |
| 28 | rest | Raw binary payload |

Chunks are sent in order. The receiver rejects a chunk whose offset does
not match the bytes already written.

### FILE_END

| Offset | Size | Field |
| --- | --- | --- |
| 0 | 16 | Transfer ID |
| 16 | 32 | SHA-256 of the complete file |

### FILE_ACK

| Offset | Size | Field |
| --- | --- | --- |
| 0 | 16 | Transfer ID |
| 16 | 1 | Status |
| 17 | 32 | SHA-256 computed by the receiver |

Status values:

| Status | Value | Meaning |
| --- | --- | --- |
| OK | 0 | Size and both SHA-256 digests match |
| Mismatch | 1 | SHA-256 or size check failed |
| Incomplete | 2 | Chunk offset/sequence error |
| Rejected | 3 | Local I/O or policy rejection |

A mismatched file is deleted and is not offered as a received attachment.
The sender treats a non-OK ACK as a failed transfer.

## 6. KEEPALIVE

While the RF session is connected and the local station is ISS, ionchat
sends `KEEPALIVE` after the configured idle interval (default 30 seconds)
with no other outbound frames. The heartbeat keeps the ARQ session open
until the operator clicks **Disconnect** or the RF link drops. IRS does
not originate keepalives.

## 7. Session rules

- Outbound text and files are queued while IRS and flushed when the local
  station becomes ISS.
- Sending while IRS also requests **Break**.
- File progress is reported as bytes accepted by the local sender or
  written by the local receiver.
- Message IDs and transfer IDs are 16 random bytes.

## 8. Compatibility

ionchat protocol version 1 is independent of IonLink's on-air protocol
version. Both stations in a chat must run a compatible ionchat frame
decoder. A station that receives an unknown type fails the session rather
than skipping the frame, because the length prefix still consumes the
payload.
