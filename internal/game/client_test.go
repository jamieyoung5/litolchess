package game

import (
	"context"
	"errors"
	"net/http/httptest"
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

func TestJoin(t *testing.T) {
	srv := httptest.NewServer(server.Route(zap.NewNop()))
	defer srv.Close()

	updates := make(chan events.Event, 8)
	action, err := join(strings.TrimPrefix(srv.URL, "http://"), "ann", func(e events.Event) { updates <- e })

	require.NoError(t, err)
	assert.Equal(t, "Push", action.String())

	select {
	case e := <-updates:
		_, ok := e.(update)
		assert.True(t, ok, "got %T", e)
	case <-time.After(time.Second):
		require.FailNow(t, "the lobby heard nothing")
	}
}

func TestJoinUnreachable(t *testing.T) {
	srv := httptest.NewServer(nil)
	addr := strings.TrimPrefix(srv.URL, "http://")
	srv.Close()

	action, err := join(addr, "ann", nil)

	assert.EqualError(t, err, "couldn't reach "+addr)
	assert.Equal(t, "Stay", action.String())
}

func TestJoinRefused(t *testing.T) {
	srv := httptest.NewServer(server.Route(zap.NewNop()))
	defer srv.Close()

	action, err := join(strings.TrimPrefix(srv.URL, "http://"), "", nil)

	assert.EqualError(t, err, "refused: name must not be empty")
	assert.Equal(t, "Stay", action.String())
}
