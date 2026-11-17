// Package sshkey reads SSH public keys used as door credentials.
//
// A key is stored as "<type> <base64>". The comment after it (usually
// user@host) is dropped, so the same key compares equal however it was pasted
// and the database can stop two members sharing one.
package sshkey

import (
	"encoding/base64"
	"encoding/binary"
	"strings"
)

var keyTypes = map[string]bool{
	"ssh-ed25519":                        true,
	"ssh-rsa":                            true,
	"ecdsa-sha2-nistp256":                true,
	"ecdsa-sha2-nistp384":                true,
	"ecdsa-sha2-nistp521":                true,
	"sk-ssh-ed25519@openssh.com":         true,
	"sk-ecdsa-sha2-nistp256@openssh.com": true,
}

// Normalise returns "<type> <base64>" for a recognisable public key.
func Normalise(text string) (string, bool) {
	fields := strings.Fields(text)
	if len(fields) < 2 || !keyTypes[fields[0]] {
		return "", false
	}
	typ, body := fields[0], fields[1]
	blob, err := base64.StdEncoding.DecodeString(body)
	if err != nil || len(blob) < 4 {
		return "", false
	}
	// The blob starts with its own type name, so a body from another key
	// type, or truncated base64, is caught here rather than at the door.
	n := binary.BigEndian.Uint32(blob)
	if uint64(len(blob)) < 4+uint64(n) || string(blob[4:4+n]) != typ {
		return "", false
	}
	return typ + " " + body, true
}
