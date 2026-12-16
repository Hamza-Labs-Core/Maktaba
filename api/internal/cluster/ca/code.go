package ca

import (
	"crypto/sha256"
	"encoding/base32"
	"strings"
)

// Code is the home's code for a CA certificate's DER (story 35.17 D5): the first 16
// characters of the RFC 4648 base32 of its SHA-256, in four groups of four
// ("K3F9-MZ7P-Q2XA-T6RD", 80 bits). An app shows the code of the CA it downloaded and the
// person compares it with the one the home's Settings show before the app pins the CA.
// The Android and Apple apps compute the same value (their tests hold TestHomeCode's).
func Code(der []byte) string {
	sum := sha256.Sum256(der)
	s := base32.StdEncoding.EncodeToString(sum[:])[:16]
	return strings.Join([]string{s[0:4], s[4:8], s[8:12], s[12:16]}, "-")
}

// Code is this CA's code.
func (c *CA) Code() string { return Code(c.Cert.Raw) }
