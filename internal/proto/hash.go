package proto

import (
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"io"
	"os"
)

// Sum256 returns the SHA-256 digest of b.
func Sum256(b []byte) [HashSize]byte {
	return sha256.Sum256(b)
}

// HashReader copies r into w while hashing, returning the digest and byte count.
func HashReader(r io.Reader, w io.Writer) ([HashSize]byte, int64, error) {
	h := sha256.New()
	var dst io.Writer = h
	if w != nil {
		dst = io.MultiWriter(h, w)
	}
	n, err := io.Copy(dst, r)
	var sum [HashSize]byte
	copy(sum[:], h.Sum(nil))
	return sum, n, err
}

// HashFile returns the SHA-256 digest and size of path.
func HashFile(path string) ([HashSize]byte, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return [HashSize]byte{}, 0, err
	}
	defer f.Close()
	return HashReader(f, nil)
}

// EqualHash reports whether two SHA-256 digests match in constant time.
func EqualHash(a, b [HashSize]byte) bool {
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

// VerifyHash returns an error when got does not match want.
func VerifyHash(got, want [HashSize]byte) error {
	if EqualHash(got, want) {
		return nil
	}
	return fmt.Errorf("proto: sha-256 mismatch")
}
