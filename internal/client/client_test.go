package client

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/coder/websocket"
	"github.com/jamieyoung5/stgui/events"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/jamieyoung5/litolchess/internal/mocks"
	"github.com/jamieyoung5/litolchess/internal/server"
	"github.com/jamieyoung5/litolchess/protocol"
)

func TestQuietly(t *testing.T) {
	ran := false
	u := quietly(func() { ran = true })

	assert.Equal(t, "Stay", u.apply().String())
	assert.True(t, ran)
}

func TestRegister(t *testing.T) {
	id := uuid.New()
	conn := mocks.NewMockConn(t)
	conn.EXPECT().Write(mock.Anything, websocket.MessageText, mock.Anything).
		Run(func(_ context.Context, _ websocket.MessageType, p []byte) {
			assert.JSONEq(t, `{"type":"register","id":0,"payload":{"name":"ann","client_version":"`+version+`"}}`, string(p))
		}).
		Return(nil)
	conn.EXPECT().Reader(mock.Anything).Return(websocket.MessageText, strings.NewReader(`{"id":"`+id.String()+`"}`), nil)

	got, welcome, err := register(context.Background(), conn, "ann")

	require.NoError(t, err)
	assert.Equal(t, id, got)
	assert.Equal(t, protocol.RegisterResponse{ID: id.String()}, welcome)
}

func TestRegisterFails(t *testing.T) {
	for _, tc := range []struct {
		name  string
		write error
		read  error
		body  string
		want  string
	}{
		{"write", errors.New("closed"), nil, "", "couldn't register"},
		{"refused", nil, websocket.CloseError{Code: protocol.StatusInvalidRegistration, Reason: "name must not be empty"}, "", "refused: name must not be empty"},
		{"no reply", nil, errors.New("timeout"), "", "no reply from server"},
		{"bad id", nil, nil, `{"id":"nope"}`, "bad reply from server"},
	} {
		conn := mocks.NewMockConn(t)
		conn.EXPECT().Write(mock.Anything, mock.Anything, mock.Anything).Return(tc.write)
		if tc.write == nil {
			conn.EXPECT().Reader(mock.Anything).Return(websocket.MessageText, strings.NewReader(tc.body), tc.read)
		}

		id, _, err := register(context.Background(), conn, "ann")

		assert.EqualError(t, err, tc.want, tc.name)
		assert.Equal(t, uuid.Nil(), id, tc.name)
	}
}

func TestLeaveDeregisters(t *testing.T) {
	conn := mocks.NewMockConn(t)
	conn.EXPECT().Write(mock.Anything, websocket.MessageText, mock.Anything).
		Run(func(_ context.Context, _ websocket.MessageType, p []byte) {
			assert.JSONEq(t, `{"type":"deregister","id":0,"payload":null}`, string(p))
		}).
		Return(nil)
	conn.EXPECT().Close(websocket.StatusNormalClosure, "").Return(nil)

	leave(conn)
}

// isolate points the config directory somewhere private to the test.
func isolate(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("AppData", dir)

	path, err := knownHostsPath()
	require.NoError(t, err)

	return path
}

// tlsServer runs a server with a self-signed certificate and returns its
// address and the fingerprint of its key.
func tlsServer(t *testing.T) (string, string) {
	t.Helper()

	srv := httptest.NewUnstartedServer(server.Route(zap.NewNop()))
	srv.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	srv.StartTLS()
	t.Cleanup(srv.Close)

	return strings.TrimPrefix(srv.URL, "https://"), protocol.Fingerprint(srv.Certificate())
}

func TestJoin(t *testing.T) {
	path := isolate(t)
	addr, fp := tlsServer(t)

	updates := make(chan events.Event, 8)
	action, err := join(addr, "ann", "", func(e events.Event) { updates <- e })

	require.NoError(t, err)
	assert.Equal(t, "Push", action.String())
	assert.Contains(t, screenOf(t, action).Render(), "you are ann "+ourTag()+" on "+addr)

	select {
	case e := <-updates:
		_, ok := e.(update)
		assert.True(t, ok, "got %T", e)
	case <-time.After(time.Second):
		require.FailNow(t, "the lobby heard nothing")
	}

	b, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, addr+" "+fp+"\n", string(b), "pinned on first use")
	assert.Equal(t, []string{addr}, servers())
}

func TestJoinKnownHost(t *testing.T) {
	path := isolate(t)
	addr, fp := tlsServer(t)
	require.NoError(t, storeKnownHost(addr, fp))

	_, err := join(addr, "ann", "", func(events.Event) {})
	require.NoError(t, err)

	b, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, addr+" "+fp+"\n", string(b), "pinned once")
}

func TestJoinAsksAboutChangedKey(t *testing.T) {
	path := isolate(t)
	addr, fp := tlsServer(t)
	require.NoError(t, storeKnownHost(addr, "0000"))
	require.NoError(t, storeKnownHost("b:2", "bbbb"))

	action, err := join(addr, "ann", "", func(events.Event) {})

	require.NoError(t, err)
	ask := screenOf(t, action)
	assert.Contains(t, ask.Render(), addr+" isn't the same server as last time")

	b, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, addr+" 0000\nb:2 bbbb\n", string(b), "the old pin stands")

	ask.Cursor.MoveTo(1, 0)
	assert.Equal(t, "Replace", ask.Cursor.Select(enter).String())

	b, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "b:2 bbbb\n"+addr+" "+fp+"\n", string(b), "the new pin replaces it")
}

func TestJoinUnreachable(t *testing.T) {
	path := isolate(t)
	srv := httptest.NewServer(nil)
	addr := strings.TrimPrefix(srv.URL, "http://")
	srv.Close()

	action, err := join(addr, "ann", "", nil)

	assert.EqualError(t, err, "couldn't reach "+addr)
	assert.Equal(t, "Stay", action.String())
	assert.NoFileExists(t, path)
}

func TestJoinNotTLS(t *testing.T) {
	path := isolate(t)
	srv := httptest.NewServer(server.Route(zap.NewNop()))
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")

	_, err := join(addr, "ann", "", nil)

	assert.EqualError(t, err, "couldn't reach "+addr)
	assert.NoFileExists(t, path)
}

func TestJoinRefused(t *testing.T) {
	isolate(t)
	addr, _ := tlsServer(t)

	action, err := join(addr, "", "", nil)

	assert.EqualError(t, err, "refused: name must not be empty")
	assert.Equal(t, "Stay", action.String())
}

func TestJoinBadKnownHosts(t *testing.T) {
	path := isolate(t)
	addr, _ := tlsServer(t)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte("nonsense\n"), 0o600))

	_, err := join(addr, "ann", "", nil)

	assert.EqualError(t, err, "couldn't load "+path)
}

func TestLoadKnownHosts(t *testing.T) {
	path := isolate(t)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte("a:1 aaaa\n\nb:2 bbbb\r\nc:3 cccc"), 0o600))
	knownHosts.Set("stale:1", "ffff")

	hosts, err := loadKnownHosts()
	require.NoError(t, err)

	assert.Equal(t, []string{"a:1", "b:2", "c:3"}, hosts)
	assert.Equal(t, 3, knownHosts.Len())
	for host, want := range map[string]string{"a:1": "aaaa", "b:2": "bbbb", "c:3": "cccc"} {
		got, ok := knownHosts.Get(host)
		assert.True(t, ok, host)
		assert.Equal(t, want, got, host)
	}
}

func TestLoadKnownHostsMissing(t *testing.T) {
	isolate(t)
	knownHosts.Set("stale:1", "ffff")

	_, err := loadKnownHosts()
	require.NoError(t, err)

	assert.Zero(t, knownHosts.Len())
}

func TestLoadKnownHostsMalformed(t *testing.T) {
	path := isolate(t)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte("a:1 aaaa\n\nnospace\n"), 0o600))

	_, err := loadKnownHosts()

	assert.EqualError(t, err, "malformed known hosts entry on line 3 of "+path)
}

func TestLoadKnownHostsUnreadable(t *testing.T) {
	path := isolate(t)
	require.NoError(t, os.MkdirAll(path, 0o700))

	_, err := loadKnownHosts()
	assert.ErrorContains(t, err, "failed to read known hosts")
}

func TestStoreKnownHost(t *testing.T) {
	path := isolate(t)

	require.NoError(t, storeKnownHost("a:1", "aaaa"))
	require.NoError(t, storeKnownHost("b:2", "bbbb"))

	b, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "a:1 aaaa\nb:2 bbbb\n", string(b))

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	info, err = os.Stat(filepath.Dir(path))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), info.Mode().Perm())

	fp, ok := knownHosts.Get("b:2")
	assert.True(t, ok)
	assert.Equal(t, "bbbb", fp)

	_, err = loadKnownHosts()
	require.NoError(t, err)
	assert.Equal(t, 2, knownHosts.Len(), "what's stored loads back")
}

func TestStoreKnownHostFails(t *testing.T) {
	path := isolate(t)
	require.NoError(t, os.MkdirAll(path, 0o700))

	assert.ErrorContains(t, storeKnownHost("a:1", "aaaa"), "failed to read known hosts")
}

func TestOurTag(t *testing.T) {
	isolate(t)
	cert, err := identity()
	require.NoError(t, err)

	want := "#" + protocol.UserID(cert.Leaf).String()[:4]
	assert.Equal(t, want, ourTag())
	assert.Contains(t, joinMenu(nil).Render(), want)

	path, err := identityPath()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte("nonsense"), 0o600))
	assert.Empty(t, ourTag())
}

func TestJoinTwiceReplacesFirst(t *testing.T) {
	isolate(t)
	addr, _ := tlsServer(t)
	updates := make(chan events.Event, 32)

	action, err := join(addr, "ann", "", func(e events.Event) { updates <- e })
	require.NoError(t, err)
	first := screenOf(t, action)

	_, err = join(addr, "ann", "", func(events.Event) {})
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		for len(updates) > 0 {
			(<-updates).(update).apply()
		}
		return strings.Contains(first.Render(), "signed in elsewhere")
	}, 2*time.Second, 5*time.Millisecond)
	assert.Contains(t, first.Render(), "signed in elsewhere")

	first.Cursor.MoveTo(0, 0)
	action = first.Cursor.Select(enter)
	assert.Equal(t, "Replace", action.String())
	assert.Contains(t, screenOf(t, action).Render(), "online:")
}

func TestJoinServerAsRun(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	cert, err := server.LoadCert(filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem"))
	require.NoError(t, err)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	// Set up as the server binary is: ServeTLS also offers HTTP/2, which a
	// websocket can't upgrade over.
	srv := &http.Server{
		Handler:   server.Route(zap.NewNop()),
		TLSConfig: server.TLSConfig(cert),
	}
	go srv.ServeTLS(ln, "", "")
	defer srv.Close()

	_, err = join(ln.Addr().String(), "ann", "", func(events.Event) {})
	require.NoError(t, err)

	fp, ok := knownHosts.Get(ln.Addr().String())
	require.True(t, ok)
	assert.Equal(t, protocol.Fingerprint(cert.Leaf), fp)
}

// fingerprintOf is the fingerprint of the key in cert.
func fingerprintOf(t *testing.T, cert tls.Certificate) string {
	t.Helper()

	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	require.NoError(t, err)

	return protocol.Fingerprint(leaf)
}

func TestIdentityCreates(t *testing.T) {
	isolate(t)
	path, err := identityPath()
	require.NoError(t, err)

	cert, err := identity()
	require.NoError(t, err)

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	info, err = os.Stat(filepath.Dir(path))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), info.Mode().Perm())

	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	require.NoError(t, err)
	key := cert.PrivateKey.(ed25519.PrivateKey)
	assert.Equal(t, key.Public(), leaf.PublicKey)
	assert.Equal(t, []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, leaf.ExtKeyUsage)
	assert.NoError(t, leaf.CheckSignature(leaf.SignatureAlgorithm, leaf.RawTBSCertificate, leaf.Signature), "self-signed")
}

func TestIdentityKeepsKey(t *testing.T) {
	isolate(t)

	first, err := identity()
	require.NoError(t, err)
	second, err := identity()
	require.NoError(t, err)

	assert.Equal(t, first.PrivateKey, second.PrivateKey)
	assert.Equal(t, fingerprintOf(t, first), fingerprintOf(t, second))
}

func TestIdentityNewKeyEachUser(t *testing.T) {
	isolate(t)
	first, err := identity()
	require.NoError(t, err)

	isolate(t)
	second, err := identity()
	require.NoError(t, err)

	assert.NotEqual(t, fingerprintOf(t, first), fingerprintOf(t, second))
}

func TestIdentityMalformed(t *testing.T) {
	for name, data := range map[string][]byte{
		"not pem":   []byte("nonsense"),
		"wrong pem": pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("x")}),
		"bad key":   pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("x")}),
	} {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			path, err := identityPath()
			require.NoError(t, err)
			require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
			require.NoError(t, os.WriteFile(path, data, 0o600))

			_, err = identity()

			assert.EqualError(t, err, "malformed identity in "+path)
			b, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, data, b, "never replaced")
		})
	}
}

func TestIdentityNotEd25519(t *testing.T) {
	isolate(t)
	path, err := identityPath()
	require.NoError(t, err)

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600))

	_, err = identity()

	assert.EqualError(t, err, "identity in "+path+" is not an ed25519 key")
}

func TestIdentityUnreadable(t *testing.T) {
	isolate(t)
	path, err := identityPath()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(path, 0o700))

	_, err = identity()

	assert.ErrorContains(t, err, "failed to read identity")
}

func TestIdentityCannotCreate(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	isolate(t)
	path, err := identityPath()
	require.NoError(t, err)
	// MkdirAll gives every new directory the mode, so lock only the last.
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.Chmod(filepath.Dir(path), 0o500))

	_, err = identity()

	assert.ErrorContains(t, err, "failed to create identity")
}

func TestJoinBadIdentity(t *testing.T) {
	path := isolate(t)
	addr, _ := tlsServer(t)
	id, err := identityPath()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(id), 0o700))
	require.NoError(t, os.WriteFile(id, []byte("nonsense"), 0o600))

	action, err := join(addr, "ann", "", nil)

	assert.EqualError(t, err, "couldn't load "+id)
	assert.Equal(t, "Stay", action.String())
	assert.NoFileExists(t, path, "never dialled")
}

func TestJoinPresentsIdentity(t *testing.T) {
	isolate(t)
	want, err := identity()
	require.NoError(t, err)

	seen := make(chan string, 1)
	route := server.Route(zap.NewNop())
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case seen <- protocol.Fingerprint(r.TLS.PeerCertificates[0]):
		default:
		}
		route.ServeHTTP(w, r)
	}))
	srv.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	srv.StartTLS()
	defer srv.Close()

	_, err = join(strings.TrimPrefix(srv.URL, "https://"), "ann", "", func(events.Event) {})
	require.NoError(t, err)

	assert.Equal(t, fingerprintOf(t, want), <-seen)
}
