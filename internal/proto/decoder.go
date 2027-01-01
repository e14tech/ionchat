package proto

import (
	"encoding/binary"
	"io"
)

// Decoder reassembles frames from a reliable byte stream that may arrive in
// arbitrary TCP read sizes, including one byte at a time.
type Decoder struct {
	buf []byte
}

// Feed appends p and returns every complete frame now available.
func (d *Decoder) Feed(p []byte) ([]Frame, error) {
	if len(p) > 0 {
		d.buf = append(d.buf, p...)
	}
	var out []Frame
	for {
		if len(d.buf) < HeaderSize {
			return out, nil
		}
		if d.buf[0] != Magic0 || d.buf[1] != Magic1 {
			return out, ErrBadMagic
		}
		if d.buf[2] != Version {
			return out, ErrBadVersion
		}
		n := int(binary.BigEndian.Uint32(d.buf[4:8]))
		if n > MaxPayload {
			return out, ErrTooLarge
		}
		total := HeaderSize + n + CRCSize
		if len(d.buf) < total {
			return out, nil
		}
		f, consumed, err := Decode(d.buf[:total])
		if err != nil {
			return out, err
		}
		out = append(out, f)
		d.buf = d.buf[consumed:]
	}
}

// ReadStream reads r until EOF or error, decoding frames as bytes arrive.
func (d *Decoder) ReadStream(r io.Reader, emit func(Frame) error) error {
	tmp := make([]byte, 256)
	for {
		n, err := r.Read(tmp)
		if n > 0 {
			frames, ferr := d.Feed(tmp[:n])
			if ferr != nil {
				return ferr
			}
			for _, f := range frames {
				if emit != nil {
					if eerr := emit(f); eerr != nil {
						return eerr
					}
				}
			}
		}
		if err == io.EOF {
			if len(d.buf) > 0 {
				return ErrTruncated
			}
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// Buffered returns the number of undecoded bytes currently held.
func (d *Decoder) Buffered() int { return len(d.buf) }
