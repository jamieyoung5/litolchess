package protocol

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
)

// Fingerprint identifies a certificate's public key, so a renewed certificate
// with the same key keeps its pin.
func Fingerprint(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(sum[:])
}
