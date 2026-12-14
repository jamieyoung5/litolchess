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
