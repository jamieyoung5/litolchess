package protocol

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"uuid"
)

// Fingerprint identifies a certificate's public key, so a renewed certificate
// with the same key keeps its pin.
func Fingerprint(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(sum[:])
}

// UserID is the player's ID: the first 16 bytes of the SHA-256 of their public
// key, so it stays the same for as long as they keep the key.
func UserID(cert *x509.Certificate) uuid.UUID {
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	id := uuid.UUID(sum[:16])
	id[6] = (id[6] & 0b0000_1111) | 0b0100_0000 // version 4 (0x40)
	id[8] = (id[8] & 0b0011_1111) | 0b1000_0000 // RFC variant 10xx_xxxx (0x80)

	return id
}
