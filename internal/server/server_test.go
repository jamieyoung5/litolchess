package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"uuid"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/jamieyoung5/littolchess/internal/protocol"
)

// serve starts a server and, once the test's connections are closed, waits
// for its handlers to finish.
func serve(t *testing.T) *httptest.Server {
	t.Helper()

	var wg sync.WaitGroup
	route := Route(zap.NewNop())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wg.Add(1)
		defer wg.Done()
		route.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		srv.Close()
		wg.Wait()
	})

	return srv
}

func dial(t *testing.T, srv *httptest.Server) *websocket.Conn {
	t.Helper()

	c, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", nil)
	require.NoError(t, err)
	t.Cleanup(func() { c.CloseNow() })

	return c
}

func join(t *testing.T, srv *httptest.Server, name string) *websocket.Conn {
	t.Helper()

	c := dial(t, srv)
	ctx := context.Background()

	req := request(t, protocol.RegisterMessageType, 0, protocol.RegisterRequest{Name: name, ClientVersion: "0.1"})
	require.NoError(t, protocol.Write(ctx, c, req))

	var resp protocol.RegisterResponse
	require.NoError(t, protocol.Read(ctx, c, &resp))
	require.NotEmpty(t, resp.ID)

	return c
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

func TestServerEndsGamesOfLeaver(t *testing.T) {
	reset(t)
	srv := serve(t)

	ann := join(t, srv, "ann")
	names(t, ann)
	bob := join(t, srv, "bob")
	names(t, ann)
	names(t, bob)

	a, _ := store.Get(idOf(t, "ann"))
	b, _ := store.Get(idOf(t, "bob"))
	g := newGame(a, b, 0)
	require.True(t, games.AddEdge(a.Info.ID, b.Info.ID, g))

	bob.CloseNow()

	var msg protocol.Envelope
	require.NoError(t, protocol.Read(context.Background(), ann, &msg))
	require.Equal(t, protocol.GameOverMessageType, msg.Type)

	var over protocol.GameOver
	require.NoError(t, json.Unmarshal(msg.Payload, &over))
	assert.Equal(t, "opponent left", over.Reason)
	assert.Equal(t, []string{"ann"}, names(t, ann))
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
