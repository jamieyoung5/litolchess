package game

import (
	"context"
	"crypto/tls"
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

	"github.com/jamieyoung5/littolchess/internal/mocks"
	"github.com/jamieyoung5/littolchess/internal/protocol"
	"github.com/jamieyoung5/littolchess/internal/server"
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

	got, err := register(context.Background(), conn, "ann")

	require.NoError(t, err)
	assert.Equal(t, id, got)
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

		id, err := register(context.Background(), conn, "ann")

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

	srv := httptest.NewTLSServer(server.Route(zap.NewNop()))
	t.Cleanup(srv.Close)

	return strings.TrimPrefix(srv.URL, "https://"), protocol.Fingerprint(srv.Certificate())
}

func TestJoin(t *testing.T) {
	path := isolate(t)
	addr, fp := tlsServer(t)

	updates := make(chan events.Event, 8)
	action, err := join(addr, "ann", func(e events.Event) { updates <- e })

	require.NoError(t, err)
	assert.Equal(t, "Push", action.String())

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
}

func TestJoinKnownHost(t *testing.T) {
	path := isolate(t)
	addr, fp := tlsServer(t)
	require.NoError(t, storeKnownHost(addr, fp))

	_, err := join(addr, "ann", func(events.Event) {})
	require.NoError(t, err)

	b, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, addr+" "+fp+"\n", string(b), "pinned once")
}

func TestJoinRefusesChangedKey(t *testing.T) {
	path := isolate(t)
	addr, _ := tlsServer(t)
	require.NoError(t, storeKnownHost(addr, "0000"))

	action, err := join(addr, "ann", nil)

	assert.EqualError(t, err, addr+"'s key has changed since you last joined")
	assert.Equal(t, "Stay", action.String())

	b, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, addr+" 0000\n", string(b), "the old pin stands")
}

func TestJoinUnreachable(t *testing.T) {
	path := isolate(t)
	srv := httptest.NewServer(nil)
	addr := strings.TrimPrefix(srv.URL, "http://")
	srv.Close()

	action, err := join(addr, "ann", nil)

	assert.EqualError(t, err, "couldn't reach "+addr)
	assert.Equal(t, "Stay", action.String())
	assert.NoFileExists(t, path)
}

func TestJoinNotTLS(t *testing.T) {
	path := isolate(t)
	srv := httptest.NewServer(server.Route(zap.NewNop()))
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")

	_, err := join(addr, "ann", nil)

	assert.EqualError(t, err, "couldn't reach "+addr)
	assert.NoFileExists(t, path)
}

func TestJoinRefused(t *testing.T) {
	isolate(t)
	addr, _ := tlsServer(t)

	action, err := join(addr, "", nil)

	assert.EqualError(t, err, "refused: name must not be empty")
	assert.Equal(t, "Stay", action.String())
}

func TestJoinBadKnownHosts(t *testing.T) {
	path := isolate(t)
	addr, _ := tlsServer(t)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte("nonsense\n"), 0o600))

	_, err := join(addr, "ann", nil)

	assert.ErrorContains(t, err, "malformed known hosts entry on line 1")
}

func TestLoadKnownHosts(t *testing.T) {
	path := isolate(t)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte("a:1 aaaa\n\nb:2 bbbb\r\nc:3 cccc"), 0o600))
	knownHosts.Set("stale:1", "ffff")

	require.NoError(t, loadKnownHosts())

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

	require.NoError(t, loadKnownHosts())

	assert.Zero(t, knownHosts.Len())
}

func TestLoadKnownHostsMalformed(t *testing.T) {
	path := isolate(t)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte("a:1 aaaa\n\nnospace\n"), 0o600))

	err := loadKnownHosts()

	assert.EqualError(t, err, "malformed known hosts entry on line 3 of "+path)
}

func TestLoadKnownHostsUnreadable(t *testing.T) {
	path := isolate(t)
	require.NoError(t, os.MkdirAll(path, 0o700))

	assert.ErrorContains(t, loadKnownHosts(), "failed to read known hosts")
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

	require.NoError(t, loadKnownHosts())
	assert.Equal(t, 2, knownHosts.Len(), "what's stored loads back")
}

func TestStoreKnownHostFails(t *testing.T) {
	path := isolate(t)
	require.NoError(t, os.MkdirAll(path, 0o700))

	assert.ErrorContains(t, storeKnownHost("a:1", "aaaa"), "failed to open known hosts")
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
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13},
	}
	go srv.ServeTLS(ln, "", "")
	defer srv.Close()

	_, err = join(ln.Addr().String(), "ann", func(events.Event) {})
	require.NoError(t, err)

	fp, ok := knownHosts.Get(ln.Addr().String())
	require.True(t, ok)
	assert.Equal(t, protocol.Fingerprint(cert.Leaf), fp)
}
