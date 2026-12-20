// Package proto implements the ionchat length-prefixed chat and file-transfer
// framing that rides on IonLink's reliable ARQ TCP data stream.
package proto

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"unicode/utf8"
)

const (
	Magic0  = 0x49 // 'I'
	Magic1  = 0x43 // 'C'
	Version = 1

	HeaderSize = 8
	CRCSize    = 4
	MaxPayload = 64 * 1024
	MaxText    = 4096
	MaxName    = 255
	ChunkSize  = 1024
	IDSize     = 16
	HashSize   = 32
)

// Type is a frame type identifier.
type Type byte

const (
	TypeText      Type = 0x01
	TypeTyping    Type = 0x02
	TypeIdle      Type = 0x03
	TypeFileStart Type = 0x04
	TypeFileChunk Type = 0x05
	TypeFileEnd   Type = 0x06
	TypeFileAck   Type = 0x07
	TypeKeepalive Type = 0x08
)

// AckStatus is the FILE_ACK verification result.
type AckStatus byte

const (
	AckOK         AckStatus = 0
	AckMismatch   AckStatus = 1
	AckIncomplete AckStatus = 2
	AckRejected   AckStatus = 3
)

var (
	ErrBadMagic     = errors.New("proto: bad magic")
	ErrBadVersion   = errors.New("proto: unsupported version")
	ErrBadCRC       = errors.New("proto: crc mismatch")
	ErrTooLarge     = errors.New("proto: payload too large")
	ErrTruncated    = errors.New("proto: truncated frame")
	ErrUnknownType  = errors.New("proto: unknown type")
	ErrInvalidUTF8  = errors.New("proto: invalid utf-8")
	ErrInvalidField = errors.New("proto: invalid field")
)

// Frame is one decoded ionchat frame.
type Frame struct {
	Type    Type
	Payload []byte
}

// Text is a decoded TEXT payload.
type Text struct {
	ID        [IDSize]byte
	UnixMilli int64
	Body      string
}

// FileStart is a decoded FILE_START payload.
type FileStart struct {
	ID     [IDSize]byte
	Size   uint64
	SHA256 [HashSize]byte
	Name   string
}

// FileChunk is a decoded FILE_CHUNK payload.
type FileChunk struct {
	ID     [IDSize]byte
	Offset uint64
	Seq    uint32
	Data   []byte
}

// FileEnd is a decoded FILE_END payload.
type FileEnd struct {
	ID     [IDSize]byte
	SHA256 [HashSize]byte
}

// FileAck is a decoded FILE_ACK payload.
type FileAck struct {
	ID     [IDSize]byte
	Status AckStatus
	SHA256 [HashSize]byte
}

// Encode serialises a frame with magic, version, type, length, payload, and CRC-32.
func Encode(f Frame) ([]byte, error) {
	if len(f.Payload) > MaxPayload {
		return nil, ErrTooLarge
	}
	if !knownType(f.Type) {
		return nil, fmt.Errorf("%w: 0x%02x", ErrUnknownType, byte(f.Type))
	}
	buf := make([]byte, HeaderSize+len(f.Payload)+CRCSize)
	buf[0] = Magic0
	buf[1] = Magic1
	buf[2] = Version
	buf[3] = byte(f.Type)
	binary.BigEndian.PutUint32(buf[4:8], uint32(len(f.Payload)))
	copy(buf[HeaderSize:], f.Payload)
	sum := crc32.ChecksumIEEE(buf[:HeaderSize+len(f.Payload)])
	binary.BigEndian.PutUint32(buf[HeaderSize+len(f.Payload):], sum)
	return buf, nil
}

// Decode parses one complete frame from b. Extra trailing bytes are ignored.
func Decode(b []byte) (Frame, int, error) {
	if len(b) < HeaderSize {
		return Frame{}, 0, ErrTruncated
	}
	if b[0] != Magic0 || b[1] != Magic1 {
		return Frame{}, 0, ErrBadMagic
	}
	if b[2] != Version {
		return Frame{}, 0, ErrBadVersion
	}
	typ := Type(b[3])
	if !knownType(typ) {
		return Frame{}, 0, fmt.Errorf("%w: 0x%02x", ErrUnknownType, b[3])
	}
	n := binary.BigEndian.Uint32(b[4:8])
	if n > MaxPayload {
		return Frame{}, 0, ErrTooLarge
	}
	total := HeaderSize + int(n) + CRCSize
	if len(b) < total {
		return Frame{}, 0, ErrTruncated
	}
	want := binary.BigEndian.Uint32(b[HeaderSize+int(n) : total])
	got := crc32.ChecksumIEEE(b[:HeaderSize+int(n)])
	if want != got {
		return Frame{}, 0, ErrBadCRC
	}
	payload := make([]byte, n)
	copy(payload, b[HeaderSize:HeaderSize+int(n)])
	return Frame{Type: typ, Payload: payload}, total, nil
}

// WriteFrame encodes f and writes it to w.
func WriteFrame(w io.Writer, f Frame) error {
	b, err := Encode(f)
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}

func knownType(t Type) bool {
	switch t {
	case TypeText, TypeTyping, TypeIdle, TypeFileStart, TypeFileChunk, TypeFileEnd, TypeFileAck, TypeKeepalive:
		return true
	default:
		return false
	}
}

// EncodeText builds a TEXT frame. The body is stored as raw UTF-8 bytes.
func EncodeText(msg Text) (Frame, error) {
	if !utf8.ValidString(msg.Body) {
		return Frame{}, ErrInvalidUTF8
	}
	if len(msg.Body) > MaxText {
		return Frame{}, ErrTooLarge
	}
	payload := make([]byte, IDSize+8+2+len(msg.Body))
	copy(payload[0:IDSize], msg.ID[:])
	binary.BigEndian.PutUint64(payload[IDSize:IDSize+8], uint64(msg.UnixMilli))
	binary.BigEndian.PutUint16(payload[IDSize+8:IDSize+10], uint16(len(msg.Body)))
	copy(payload[IDSize+10:], msg.Body)
	return Frame{Type: TypeText, Payload: payload}, nil
}

// DecodeText parses a TEXT payload. Invalid UTF-8 is replaced with U+FFFD
// so a corrupted body cannot panic the session or UI.
func DecodeText(payload []byte) (Text, error) {
	if len(payload) < IDSize+8+2 {
		return Text{}, ErrTruncated
	}
	var msg Text
	copy(msg.ID[:], payload[0:IDSize])
	msg.UnixMilli = int64(binary.BigEndian.Uint64(payload[IDSize : IDSize+8]))
	n := int(binary.BigEndian.Uint16(payload[IDSize+8 : IDSize+10]))
	if IDSize+10+n != len(payload) {
		return Text{}, ErrInvalidField
	}
	msg.Body = SanitizeUTF8Bytes(payload[IDSize+10:])
	return msg, nil
}

// EncodeTyping builds a TYPING presence ping with an empty payload.
func EncodeTyping() Frame { return Frame{Type: TypeTyping} }

// EncodeIdle builds an IDLE presence ping with an empty payload.
func EncodeIdle() Frame { return Frame{Type: TypeIdle} }

// EncodeKeepalive builds a KEEPALIVE heartbeat with an empty payload.
func EncodeKeepalive() Frame { return Frame{Type: TypeKeepalive} }

// EncodeFileStart builds a FILE_START frame. The filename is stored as raw UTF-8 bytes.
func EncodeFileStart(fs FileStart) (Frame, error) {
	if !utf8.ValidString(fs.Name) {
		return Frame{}, ErrInvalidUTF8
	}
	if fs.Name == "" || len(fs.Name) > MaxName {
		return Frame{}, ErrInvalidField
	}
	payload := make([]byte, IDSize+8+HashSize+2+len(fs.Name))
	copy(payload[0:IDSize], fs.ID[:])
	binary.BigEndian.PutUint64(payload[IDSize:IDSize+8], fs.Size)
	copy(payload[IDSize+8:IDSize+8+HashSize], fs.SHA256[:])
	binary.BigEndian.PutUint16(payload[IDSize+8+HashSize:IDSize+10+HashSize], uint16(len(fs.Name)))
	copy(payload[IDSize+10+HashSize:], fs.Name)
	return Frame{Type: TypeFileStart, Payload: payload}, nil
}

// DecodeFileStart parses a FILE_START payload.
func DecodeFileStart(payload []byte) (FileStart, error) {
	if len(payload) < IDSize+8+HashSize+2 {
		return FileStart{}, ErrTruncated
	}
	var fs FileStart
	copy(fs.ID[:], payload[0:IDSize])
	fs.Size = binary.BigEndian.Uint64(payload[IDSize : IDSize+8])
	copy(fs.SHA256[:], payload[IDSize+8:IDSize+8+HashSize])
	n := int(binary.BigEndian.Uint16(payload[IDSize+8+HashSize : IDSize+10+HashSize]))
	if IDSize+10+HashSize+n != len(payload) {
		return FileStart{}, ErrInvalidField
	}
	name := payload[IDSize+10+HashSize:]
	if n == 0 || n > MaxName {
		return FileStart{}, ErrInvalidField
	}
	fs.Name = ClipFilename(SanitizeUTF8Bytes(name))
	return fs, nil
}

// EncodeFileChunk builds a FILE_CHUNK frame.
func EncodeFileChunk(ch FileChunk) (Frame, error) {
	if len(ch.Data) > MaxPayload-IDSize-8-4 {
		return Frame{}, ErrTooLarge
	}
	payload := make([]byte, IDSize+8+4+len(ch.Data))
	copy(payload[0:IDSize], ch.ID[:])
	binary.BigEndian.PutUint64(payload[IDSize:IDSize+8], ch.Offset)
	binary.BigEndian.PutUint32(payload[IDSize+8:IDSize+12], ch.Seq)
	copy(payload[IDSize+12:], ch.Data)
	return Frame{Type: TypeFileChunk, Payload: payload}, nil
}

// DecodeFileChunk parses a FILE_CHUNK payload.
func DecodeFileChunk(payload []byte) (FileChunk, error) {
	if len(payload) < IDSize+8+4 {
		return FileChunk{}, ErrTruncated
	}
	var ch FileChunk
	copy(ch.ID[:], payload[0:IDSize])
	ch.Offset = binary.BigEndian.Uint64(payload[IDSize : IDSize+8])
	ch.Seq = binary.BigEndian.Uint32(payload[IDSize+8 : IDSize+12])
	ch.Data = append([]byte(nil), payload[IDSize+12:]...)
	return ch, nil
}

// EncodeFileEnd builds a FILE_END frame.
func EncodeFileEnd(fe FileEnd) Frame {
	payload := make([]byte, IDSize+HashSize)
	copy(payload[0:IDSize], fe.ID[:])
	copy(payload[IDSize:], fe.SHA256[:])
	return Frame{Type: TypeFileEnd, Payload: payload}
}

// DecodeFileEnd parses a FILE_END payload.
func DecodeFileEnd(payload []byte) (FileEnd, error) {
	if len(payload) != IDSize+HashSize {
		return FileEnd{}, ErrInvalidField
	}
	var fe FileEnd
	copy(fe.ID[:], payload[0:IDSize])
	copy(fe.SHA256[:], payload[IDSize:])
	return fe, nil
}

// EncodeFileAck builds a FILE_ACK frame.
func EncodeFileAck(ack FileAck) Frame {
	payload := make([]byte, IDSize+1+HashSize)
	copy(payload[0:IDSize], ack.ID[:])
	payload[IDSize] = byte(ack.Status)
	copy(payload[IDSize+1:], ack.SHA256[:])
	return Frame{Type: TypeFileAck, Payload: payload}
}

// DecodeFileAck parses a FILE_ACK payload.
func DecodeFileAck(payload []byte) (FileAck, error) {
	if len(payload) != IDSize+1+HashSize {
		return FileAck{}, ErrInvalidField
	}
	var ack FileAck
	copy(ack.ID[:], payload[0:IDSize])
	ack.Status = AckStatus(payload[IDSize])
	copy(ack.SHA256[:], payload[IDSize+1:])
	return ack, nil
}
