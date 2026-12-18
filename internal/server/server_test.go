package server

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/jamieyoung5/litolchess/protocol"
)

// serve starts a server and, once the test's connections are closed, waits
// for its handlers to finish.
func serve(t *testing.T) *httptest.Server {
	t.Helper()

	var wg sync.WaitGroup
	route := Route(zap.NewNop())
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wg.Add(1)
		defer wg.Done()
		route.ServeHTTP(w, r)
	}))
	srv.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	srv.StartTLS()
	t.Cleanup(func() {
		srv.Close()
		wg.Wait()
	})

	return srv
}

// identity is a self-signed certificate for a new key, standing in for a
// client's id_ed25519.
func identity(t *testing.T) tls.Certificate {
	t.Helper()

	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotBefore:    time.Now(),
		NotAfter:     time.Now().Add(time.Hour),
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	require.NoError(t, err)

	leaf, err := x509.ParseCertificate(der)
	require.NoError(t, err)

	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
}

// dialAs connects to the server presenting cert, or no certificate if it's nil.
func dialAs(t *testing.T, srv *httptest.Server, cert *tls.Certificate) (*websocket.Conn, error) {
	t.Helper()

	transport := srv.Client().Transport.(*http.Transport).Clone()
	if cert != nil {
		transport.TLSClientConfig.Certificates = []tls.Certificate{*cert}
	}

	c, _, err := websocket.Dial(context.Background(), "wss"+strings.TrimPrefix(srv.URL, "https")+"/ws", &websocket.DialOptions{
		HTTPClient: &http.Client{Transport: transport},
	})
	if err == nil {
		t.Cleanup(func() { c.CloseNow() })
	}

	return c, err
}

// dial connects as a new user.
func dial(t *testing.T, srv *httptest.Server) *websocket.Conn {
	t.Helper()

	cert := identity(t)
	c, err := dialAs(t, srv, &cert)
	require.NoError(t, err)

	return c
}

func join(t *testing.T, srv *httptest.Server, name string) *websocket.Conn {
	t.Helper()

	c := dial(t, srv)
	signIn(t, c, name)

	return c
}

// joinAs is join with a given identity, and returns the ID the server gave.
func joinAs(t *testing.T, srv *httptest.Server, cert tls.Certificate, name string) (*websocket.Conn, string) {
	t.Helper()

	c, err := dialAs(t, srv, &cert)
	require.NoError(t, err)

	return c, signIn(t, c, name).ID
}

// signIn registers c as name and returns the server's welcome.
func signIn(t *testing.T, c *websocket.Conn, name string) protocol.RegisterResponse {
	t.Helper()

	ctx := context.Background()
	req := request(t, protocol.RegisterMessageType, 0, protocol.RegisterRequest{Name: name, ClientVersion: "0.1"})
	require.NoError(t, protocol.Write(ctx, c, req))

	var resp protocol.RegisterResponse
	require.NoError(t, protocol.Read(ctx, c, &resp))
	require.NotEmpty(t, resp.ID)

	return resp
}

// names reads a users message and returns who's online.
func names(t *testing.T, c *websocket.Conn) []string {
	t.Helper()

	var msg protocol.Envelope
	require.NoError(t, protocol.Read(context.Background(), c, &msg))
	require.Equal(t, protocol.UsersMessageType, msg.Type)

	var infos []protocol.UserInfo
	require.NoError(t, json.Unmarshal(msg.Payload, &infos))

	var out []string
	for _, info := range infos {
		out = append(out, info.Name)
	}
	return out
}

func TestServerJoinAndLeave(t *testing.T) {
	reset(t)
	srv := serve(t)

	ann := join(t, srv, "ann")
	assert.Equal(t, []string{"ann"}, names(t, ann))

	bob := join(t, srv, "bob")
	assert.Equal(t, []string{"ann", "bob"}, names(t, ann))
	assert.Equal(t, []string{"ann", "bob"}, names(t, bob))

	require.NoError(t, protocol.Write(context.Background(), bob, protocol.Envelope{Type: protocol.DeregisterMessageType}))
	_, _, err := bob.Read(context.Background())
	assert.Equal(t, websocket.StatusNormalClosure, websocket.CloseStatus(err))

	assert.Equal(t, []string{"ann"}, names(t, ann))
}

func TestServerRefusesBadRegistration(t *testing.T) {
	reset(t)
	srv := serve(t)

	c := dial(t, srv)
	require.NoError(t, protocol.Write(context.Background(), c, protocol.Envelope{Type: protocol.MoveMessageType}))

	var resp protocol.RegisterResponse
	err := protocol.Read(context.Background(), c, &resp)
	assert.Equal(t, protocol.StatusInvalidRegistration, websocket.CloseStatus(err))
}

// serverGame starts a game between two registered users.
func serverGame(t *testing.T, white, black string) *Game {
	t.Helper()

	w, _ := store.Get(idOf(t, white))
	b, _ := store.Get(idOf(t, black))
	g := newGame(w.Info, b.Info, 0)
	require.True(t, g.add())
	t.Cleanup(func() { g.finish() })

	return g
}

func TestServerForfeitsLeaverAfterGrace(t *testing.T) {
	reset(t)
	graceFor = 50 * time.Millisecond
	t.Cleanup(func() { graceFor = 2 * time.Minute })
	srv := serve(t)

	ann := join(t, srv, "ann")
	names(t, ann)
	bob := join(t, srv, "bob")
	names(t, ann)
	names(t, bob)
	serverGame(t, "ann", "bob")

	bob.CloseNow()
	assert.Equal(t, []string{"ann"}, names(t, ann))

	var msg protocol.Envelope
	require.NoError(t, protocol.Read(context.Background(), ann, &msg))
	require.Equal(t, protocol.GameOverMessageType, msg.Type)

	var over protocol.GameOver
	require.NoError(t, json.Unmarshal(msg.Payload, &over))
	assert.Equal(t, "opponent left", over.Reason)
	assert.Equal(t, "white", over.Winner)
}

func TestServerKeepsChallengeOnReturn(t *testing.T) {
	reset(t)
	srv := serve(t)
	cert := identity(t)

	ann := join(t, srv, "ann")
	names(t, ann)
	bob, _ := joinAs(t, srv, cert, "bob")
	names(t, ann)
	names(t, bob)

	send := request(t, protocol.ChallengeMessageType, 1, protocol.ChallengeRequest{ID: idOf(t, "bob"), Limit: time.Minute})
	require.NoError(t, protocol.Write(context.Background(), ann, send))

	var msg protocol.Envelope
	require.NoError(t, protocol.Read(context.Background(), bob, &msg))
	require.Equal(t, protocol.ChallengeMessageType, msg.Type)
	require.NoError(t, protocol.Read(context.Background(), ann, &msg))
	require.Equal(t, protocol.ChallengeMessageType, msg.Type)

	bob.CloseNow()
	assert.Equal(t, []string{"ann"}, names(t, ann))

	again, err := dialAs(t, srv, &cert)
	require.NoError(t, err)
	resp := signIn(t, again, "bob")

	require.Len(t, resp.Challenges, 1)
	assert.Equal(t, "ann", resp.Challenges[0].User.Name)
	assert.False(t, resp.Challenges[0].Sent)
	assert.Equal(t, time.Minute, resp.Challenges[0].Limit)
	assert.Equal(t, []string{"ann", "bob"}, names(t, ann), "no rejection first")
}

func TestServerResumesGameOnReturn(t *testing.T) {
	reset(t)
	srv := serve(t)
	cert := identity(t)

	ann := join(t, srv, "ann")
	names(t, ann)
	bob, _ := joinAs(t, srv, cert, "bob")
	names(t, ann)
	names(t, bob)

	g := serverGame(t, "ann", "bob")
	a, _ := store.Get(idOf(t, "ann"))
	_, err := g.play(a, mv("e2", "e4"))
	require.NoError(t, err)

	bob.CloseNow()
	assert.Equal(t, []string{"ann"}, names(t, ann))

	again, err := dialAs(t, srv, &cert)
	require.NoError(t, err)
	resp := signIn(t, again, "bob")

	require.Len(t, resp.Games, 1)
	assert.Equal(t, "ann", resp.Games[0].Opponent.Name)
	assert.Equal(t, "black", resp.Games[0].Side)
	assert.Equal(t, []protocol.Ply{protocol.Ply(mv("e2", "e4"))}, resp.Games[0].Moves)

	assert.Equal(t, []string{"ann", "bob"}, names(t, ann), "no game over first")
	assert.False(t, g.ended)
}

// idOf finds a registered user by name.
func idOf(t *testing.T, name string) uuid.UUID {
	t.Helper()

	for _, u := range store.Values() {
		if u.Info.Name == name {
			return u.Info.ID
		}
	}
	require.FailNow(t, "no user "+name)
	return uuid.UUID{}
}

func TestServerRequiresClientCertificate(t *testing.T) {
	reset(t)
	srv := serve(t)

	_, err := dialAs(t, srv, nil)

	assert.Error(t, err)
}

func TestServerIDComesFromKey(t *testing.T) {
	reset(t)
	srv := serve(t)
	cert := identity(t)

	_, id := joinAs(t, srv, cert, "ann")

	assert.Equal(t, protocol.UserID(cert.Leaf).String(), id)
}

func TestServerReplacesOlderConnection(t *testing.T) {
	reset(t)
	srv := serve(t)
	cert := identity(t)

	first, id := joinAs(t, srv, cert, "ann")
	assert.Equal(t, []string{"ann"}, names(t, first))

	second, again := joinAs(t, srv, cert, "ann")
	assert.Equal(t, id, again)

	_, _, err := first.Read(context.Background())
	assert.Equal(t, protocol.StatusNewUserConnection, websocket.CloseStatus(err))

	assert.Equal(t, []string{"ann"}, names(t, second))
	_, ok := store.Get(uuid.MustParse(id))
	require.True(t, ok, "the old connection's cleanup left the new one alone")
	assert.Equal(t, 1, store.Len())

	// The new connection still works.
	require.NoError(t, protocol.Write(context.Background(), second, protocol.Envelope{Type: protocol.DeregisterMessageType}))
	_, _, err = second.Read(context.Background())
	assert.Equal(t, websocket.StatusNormalClosure, websocket.CloseStatus(err))
}
