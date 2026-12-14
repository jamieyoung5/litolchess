package server

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jamieyoung5/littolchess/internal/protocol"
)

// certPaths are where a test keeps its certificate and key.
func certPaths(t *testing.T) (string, string) {
	dir := filepath.Join(t.TempDir(), "littolchess-server")
	return filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
}

func TestLoadCertCreates(t *testing.T) {
	certPath, keyPath := certPaths(t)

	cert, err := LoadCert(certPath, keyPath)
	require.NoError(t, err)
	require.NotNil(t, cert.Leaf)

	assert.Equal(t, "littolchess", cert.Leaf.Subject.CommonName)
	assert.True(t, cert.Leaf.NotAfter.After(cert.Leaf.NotBefore.AddDate(99, 0, 0)))

	for path, want := range map[string]os.FileMode{keyPath: 0o600, certPath: 0o644, filepath.Dir(keyPath): 0o700} {
		info, err := os.Stat(path)
		require.NoError(t, err)
		assert.Equal(t, want, info.Mode().Perm(), path)
	}
}

func TestLoadCertKeepsKey(t *testing.T) {
	certPath, keyPath := certPaths(t)

	first, err := LoadCert(certPath, keyPath)
	require.NoError(t, err)
	again, err := LoadCert(certPath, keyPath)
	require.NoError(t, err)

	assert.Equal(t, protocol.Fingerprint(first.Leaf), protocol.Fingerprint(again.Leaf))
}

func TestLoadCertNewKeyEachServer(t *testing.T) {
	a, err := LoadCert(certPaths(t))
	require.NoError(t, err)
	b, err := LoadCert(certPaths(t))
	require.NoError(t, err)

	assert.NotEqual(t, protocol.Fingerprint(a.Leaf), protocol.Fingerprint(b.Leaf))
}

func TestLoadCertRefusesLoneHalf(t *testing.T) {
	for _, keep := range []string{"cert", "key"} {
		certPath, keyPath := certPaths(t)
		_, err := LoadCert(certPath, keyPath)
		require.NoError(t, err)

		lone, gone := certPath, keyPath
		if keep == "key" {
			lone, gone = keyPath, certPath
		}
		before, err := os.ReadFile(lone)
		require.NoError(t, err)
		require.NoError(t, os.Remove(gone))

		_, err = LoadCert(certPath, keyPath)
		assert.EqualError(t, err, lone+" exists without its pair", keep)

		after, err := os.ReadFile(lone)
		require.NoError(t, err)
		assert.Equal(t, before, after, "the %s is left alone", keep)
		assert.NoFileExists(t, gone, keep)
	}
}

func TestLoadCertGarbage(t *testing.T) {
	certPath, keyPath := certPaths(t)
	require.NoError(t, os.MkdirAll(filepath.Dir(certPath), 0o700))
	require.NoError(t, os.WriteFile(certPath, []byte("junk"), 0o644))
	require.NoError(t, os.WriteFile(keyPath, []byte("junk"), 0o600))

	_, err := LoadCert(certPath, keyPath)

	assert.ErrorContains(t, err, "failed to load certificate")
}

func TestLoadCertCannotCreate(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}

	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { os.Chmod(dir, 0o700) })

	_, err := LoadCert(filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem"))

	assert.ErrorContains(t, err, "failed to create")
}

func TestLoadCertServesTLS(t *testing.T) {
	cert, err := LoadCert(certPaths(t))
	require.NoError(t, err)

	srv := httptest.NewUnstartedServer(http.NotFoundHandler())
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13}
	srv.StartTLS()
	defer srv.Close()

	conn, err := tls.Dial("tcp", srv.Listener.Addr().String(), &tls.Config{InsecureSkipVerify: true})
	require.NoError(t, err)
	defer conn.Close()

	peer := conn.ConnectionState().PeerCertificates[0]
	assert.Equal(t, protocol.Fingerprint(cert.Leaf), protocol.Fingerprint(peer))
}
