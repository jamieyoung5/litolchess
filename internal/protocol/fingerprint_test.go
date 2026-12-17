package protocol_test

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jamieyoung5/littolchess/internal/protocol"
)

func TestFingerprint(t *testing.T) {
	srv := httptest.NewTLSServer(nil)
	defer srv.Close()
	cert := srv.Certificate()

	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	assert.Equal(t, hex.EncodeToString(sum[:]), protocol.Fingerprint(cert))
	assert.Len(t, protocol.Fingerprint(cert), 64)
}

func TestUserID(t *testing.T) {
	srv := httptest.NewTLSServer(nil)
	defer srv.Close()
	cert := srv.Certificate()

	id := protocol.UserID(cert)
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)

	assert.Equal(t, id, protocol.UserID(cert), "same key, same ID")
	assert.Equal(t, sum[:6], id[:6], "taken from the key's hash")
	assert.Equal(t, sum[9:16], id[9:16])
	assert.Equal(t, byte(0x40), id[6]&0xf0, "version 4")
	assert.Equal(t, byte(0x80), id[8]&0xc0, "RFC variant")
}
