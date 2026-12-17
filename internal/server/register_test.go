package server

import (
	"context"
	"errors"
	"strings"
	"testing"
	"uuid"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/jamieyoung5/littolchess/internal/mocks"
	"github.com/jamieyoung5/littolchess/internal/protocol"
)

func TestValidate(t *testing.T) {
	for _, tc := range []struct {
		name string
		req  protocol.RegisterRequest
		err  string
	}{
		{"ok", protocol.RegisterRequest{Name: "ann", ClientVersion: "0.1"}, ""},
		{"no name", protocol.RegisterRequest{ClientVersion: "0.1"}, "name must not be empty"},
		{"long name", protocol.RegisterRequest{Name: strings.Repeat("a", 25), ClientVersion: "0.1"}, "name max length is 24"},
		{"longest name", protocol.RegisterRequest{Name: strings.Repeat("a", 24), ClientVersion: "0.1"}, ""},
		{"no version", protocol.RegisterRequest{Name: "ann"}, "client version must not be empty"},
		{"long version", protocol.RegisterRequest{Name: "ann", ClientVersion: "1234567"}, "invalid client version"},
	} {
		err := validate(tc.req)
		if tc.err == "" {
			assert.NoError(t, err, tc.name)
		} else {
			assert.EqualError(t, err, tc.err, tc.name)
		}
	}
}

// registering is a user whose connection sends body.
func registering(t *testing.T, body string) (*User, chan any) {
	t.Helper()

	conn := mocks.NewMockConn(t)
	conn.EXPECT().Reader(mock.Anything).Return(websocket.MessageText, strings.NewReader(body), nil)

	queue := make(chan any, 1)
	return newUser(conn, queue, zap.NewNop(), uuid.New()), queue
}

func TestRegister(t *testing.T) {
	reset(t)
	u, queue := registering(t, `{"type":"register","payload":{"name":"ann","client_version":"0.1"}}`)

	require.NoError(t, register(context.Background(), u))

	assert.Equal(t, "ann", u.Info.Name)
	assert.Equal(t, u.Info.ID.String()[:4], u.Info.DisplayID)
	assert.Equal(t, "0.1", u.Client.Version)

	got, ok := store.Get(u.Info.ID)
	require.True(t, ok)
	assert.Same(t, u, got)

	assert.Equal(t, protocol.RegisterResponse{ID: u.Info.ID.String()}, <-queue)
}

func TestRegisterRefuses(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		err  string
	}{
		{"not json", `{`, "malformed message"},
		{"wrong type", `{"type":"move","payload":{}}`, "expected registration, got move"},
		{"bad payload", `{"type":"register","payload":"ann"}`, "malformed message payload"},
		{"invalid", `{"type":"register","payload":{"name":"","client_version":"0.1"}}`, "name must not be empty"},
	} {
		reset(t)
		u, _ := registering(t, tc.body)

		assert.EqualError(t, register(context.Background(), u), tc.err, tc.name)
		assert.Zero(t, store.Len(), tc.name)
	}
}

func TestRegisterReadFails(t *testing.T) {
	reset(t)
	conn := mocks.NewMockConn(t)
	conn.EXPECT().Reader(mock.Anything).Return(0, nil, errors.New("gone"))
	u := newUser(conn, make(chan any, 1), zap.NewNop(), uuid.New())

	assert.EqualError(t, register(context.Background(), u), "malformed message")
}
