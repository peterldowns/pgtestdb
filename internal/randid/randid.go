// Package randid generates cryptographically random hexadecimal identifiers.
package randid

import (
	"crypto/rand"
	"encoding/hex"
)

// NumBytes is the number of random bytes (48 bits / 12 hex characters) used
// when generating an ID. With a 32-char MD5 template hash, the resulting
// instance name "testdb_tpl_<32>_inst_<12>" is 61 bytes, staying within
// PostgreSQL's 63-byte identifier limit.
const NumBytes = 6

// New returns a cryptographically random 12-character lowercase hex string.
func New() (string, error) {
	b := make([]byte, NumBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Prefixed returns "<prefix>_<id>" using a cryptographically random hex ID.
func Prefixed(prefix string) (string, error) {
	id, err := New()
	if err != nil {
		return "", err
	}
	return prefix + "_" + id, nil
}
