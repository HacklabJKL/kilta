package sshkey

import "testing"

const key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBi5ZHnJ1MXb6xBjJsYSu5CsIK9hW/uIo3Wz0Yb2cRfV"

func TestNormaliseDropsTheComment(t *testing.T) {
	got, ok := Normalise("  " + key + " someone@laptop\n")
	if !ok || got != key {
		t.Errorf("Normalise = %q, %v", got, ok)
	}
}

func TestNormaliseRejectsKeysThatAreNot(t *testing.T) {
	for _, in := range []string{
		"",
		"ssh-ed25519",
		"ssh-dss " + key[12:],          // type not accepted
		"ssh-rsa " + key[12:],          // body is an ed25519 key
		"ssh-ed25519 AAAAC3NzaC1lZDI1", // truncated inside the type name
		"ssh-ed25519 not-base64!",
	} {
		if _, ok := Normalise(in); ok {
			t.Errorf("Normalise(%q) should fail", in)
		}
	}
}
