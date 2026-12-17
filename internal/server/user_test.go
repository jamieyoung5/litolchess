package server

import (
	"context"
	"encoding/json"
	"testing"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/jamieyoung5/littolchess/internal/mocks"
	"github.com/jamieyoung5/littolchess/internal/protocol"
)

func TestNewUser(t *testing.T) {
	queue := make(chan any)
	id := uuid.New()
	u := newUser(nil, queue, zap.NewNop(), id)

	assert.Equal(t, id, u.Info.ID)
	assert.Equal(t, (chan<- any)(queue), u.queue)
}

func TestSend(t *testing.T) {
	reset(t)
	u := newTester(t, "ann")

	require.NoError(t, u.send(context.Background(), "hi"))
	assert.Equal(t, "hi", <-u.queue)
}

func TestSendGivesUp(t *testing.T) {
	u := newUser(nil, make(chan any), zap.NewNop(), uuid.New())

	assert.ErrorIs(t, u.send(cancelled(), "hi"), context.Canceled)
}

func TestReply(t *testing.T) {
	reset(t)
	u := newTester(t, "ann")

	assert.False(t, u.reply(context.Background(), protocol.DrawMessageType, 4, protocol.Draw{}))
	expect[protocol.Draw](t, u, protocol.DrawMessageType, 4)
}

func TestReplyClosesWhenStuck(t *testing.T) {
	conn := mocks.NewMockConn(t)
	conn.EXPECT().Close(protocol.StatusResponseTimeout, "context canceled").Return(nil)
	u := newUser(conn, make(chan any), zap.NewNop(), uuid.New())

	assert.True(t, u.reply(cancelled(), protocol.DrawMessageType, 4, protocol.Draw{}))
}

func TestReplyClosesWhenUnmarshalable(t *testing.T) {
	conn := mocks.NewMockConn(t)
	conn.EXPECT().Close(protocol.StatusResponseTimeout, mock.Anything).Return(nil)
	u := newUser(conn, make(chan any, 1), zap.NewNop(), uuid.New())

	assert.True(t, u.reply(context.Background(), protocol.DrawMessageType, 4, make(chan int)))
}

func TestEnvelope(t *testing.T) {
	env, err := envelope(protocol.ResignMessageType, 7, protocol.Resign{})

	require.NoError(t, err)
	assert.Equal(t, protocol.ResignMessageType, env.Type)
	assert.Equal(t, 7, env.ID)
	assert.True(t, json.Valid(env.Payload))
}

func TestEnvelopeUnmarshalable(t *testing.T) {
	_, err := envelope(protocol.ResignMessageType, 7, make(chan int))

	assert.Error(t, err)
}

func TestOnlineSortsByName(t *testing.T) {
	users := []*User{
		{Info: protocol.UserInfo{Name: "cat"}},
		{Info: protocol.UserInfo{Name: "ann"}},
		{Info: protocol.UserInfo{Name: "bob"}},
	}

	infos := online(users)

	require.Len(t, infos, 3)
	assert.Equal(t, "ann", infos[0].Name)
	assert.Equal(t, "bob", infos[1].Name)
	assert.Equal(t, "cat", infos[2].Name)
}

func TestBroadcastUsers(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")

	broadcastUsers()

	for _, u := range []*tester{ann, bob} {
		infos := expect[[]protocol.UserInfo](t, u, protocol.UsersMessageType, 0)
		require.Len(t, infos, 2)
		assert.Equal(t, "ann", infos[0].Name)
		assert.Equal(t, "bob", infos[1].Name)
	}
}

func TestBroadcastUsersSkipsFullQueue(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	ann.User.queue = make(chan any)
	bob := newTester(t, "bob")

	broadcastUsers()

	expect[[]protocol.UserInfo](t, bob, protocol.UsersMessageType, 0)
}
