package server

import (
	"context"
	"encoding/json"
	"iter"
	"testing"
	"time"
	"uuid"

	"github.com/jamieyoung5/gostrc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/jamieyoung5/litolchess/internal/chess"
	"github.com/jamieyoung5/litolchess/internal/mocks"
	"github.com/jamieyoung5/litolchess/protocol"
)

// wait is how long a test waits for a message that should come.
const wait = time.Second

// reset empties the package's shared state.
func reset(t *testing.T) {
	t.Helper()

	// Emptied rather than replaced, since a grace timer from an earlier test
	// may still be using them.
	store.RemoveAll()
	for k := range challenges.All() {
		challenges.RemoveEdge(k.From, k.To)
	}
	for k := range games.All() {
		games.RemoveEdge(k.From, k.To)
	}

	awayMu.Lock()
	for _, timer := range away {
		timer.Stop()
	}
	away = make(map[uuid.UUID]*time.Timer)
	awayMu.Unlock()
}

// edges counts the edges of a graph.
func edges[E any](all iter.Seq2[gostrc.EdgeKey[uuid.UUID], E]) int {
	n := 0
	for range all {
		n++
	}

	return n
}

// tester is a registered user whose messages land on queue.
type tester struct {
	*User
	queue chan any
	conn  *mocks.MockConn
}

func newTester(t *testing.T, name string) *tester {
	t.Helper()

	queue := make(chan any, 32)
	conn := mocks.NewMockConn(t)
	u := newUser(conn, queue, zap.NewNop(), uuid.New())
	u.Info.Name = name
	store.Set(u.Info.ID, u)

	return &tester{User: u, queue: queue, conn: conn}
}

// next is the next message sent to the user.
func (tu *tester) next(t *testing.T) protocol.Envelope {
	t.Helper()

	select {
	case msg := <-tu.queue:
		env, ok := msg.(protocol.Envelope)
		require.True(t, ok, "got %T", msg)
		return env
	case <-time.After(wait):
		require.FailNow(t, "no message for "+tu.Info.Name)
		return protocol.Envelope{}
	}
}

// quiet checks nothing more was sent to the user.
func (tu *tester) quiet(t *testing.T) {
	t.Helper()

	select {
	case msg := <-tu.queue:
		assert.Fail(t, "unexpected message", "%s got %+v", tu.Info.Name, msg)
	default:
	}
}

// expect reads the next message, checks its type and id, and decodes it.
func expect[T any](t *testing.T, tu *tester, typ protocol.MessageType, id int) T {
	t.Helper()

	env := tu.next(t)
	require.Equal(t, typ, env.Type, "%s", env.Payload)
	assert.Equal(t, id, env.ID)

	var v T
	require.NoError(t, json.Unmarshal(env.Payload, &v))

	return v
}

// expectError reads the next message as an error.
func expectError(t *testing.T, tu *tester, id int, typ protocol.ErrorType, message string) {
	t.Helper()

	e := expect[protocol.Error](t, tu, protocol.ErrorMessageType, id)
	assert.Equal(t, typ, e.Type)
	assert.Contains(t, e.Message, message)
}

// request is a message from the client.
func request(t *testing.T, typ protocol.MessageType, id int, v any) protocol.Envelope {
	t.Helper()

	payload, err := json.Marshal(v)
	require.NoError(t, err)

	return protocol.Envelope{Type: typ, ID: id, Payload: payload}
}

// malformed is a message whose payload won't decode.
func malformed(typ protocol.MessageType) protocol.Envelope {
	return protocol.Envelope{Type: typ, ID: 9, Payload: json.RawMessage(`"nope"`)}
}

// startPlaying puts white and black in a game and returns it.
func startPlaying(t *testing.T, white, black *tester, limit time.Duration) *Game {
	t.Helper()

	g := newGame(white.Info, black.Info, limit)
	require.True(t, g.add())
	t.Cleanup(func() { g.finish() })

	return g
}

// sq is a square written "e4", as a row and column.
func sq(s string) (int, int) {
	return chess.Size - int(s[1]-'0'), int(s[0] - 'a')
}

// mv is a move written as two squares.
func mv(from, to string) chess.Move {
	fr, fc := sq(from)
	tr, tc := sq(to)
	return chess.Move{FromRow: fr, FromCol: fc, ToRow: tr, ToCol: tc}
}

// cancelled is a context that's already done.
func cancelled() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}
