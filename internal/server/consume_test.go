package server

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/jamieyoung5/littolchess/internal/protocol"
)

func TestConsumeStopsOnHangUp(t *testing.T) {
	reset(t)
	u := newTester(t, "ann")
	u.conn.EXPECT().Reader(mock.Anything).Return(0, nil, websocket.CloseError{Code: websocket.StatusGoingAway})

	u.consume(context.Background())
}

func TestConsumeClosesOnBadMessage(t *testing.T) {
	reset(t)
	u := newTester(t, "ann")
	u.conn.EXPECT().Reader(mock.Anything).Return(0, nil, errors.New("junk"))
	u.conn.EXPECT().Close(protocol.StatusInvalidMessage, "malformed message").Return(nil)

	u.consume(context.Background())
}

func TestConsumeHandlesUntilDone(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")

	challenge := `{"type":"challenge","id":1,"payload":{"id":"` + bob.Info.ID.String() + `"}}`
	ann.conn.EXPECT().Reader(mock.Anything).Return(websocket.MessageText, strings.NewReader(challenge), nil).Once()
	ann.conn.EXPECT().Reader(mock.Anything).Return(websocket.MessageText, strings.NewReader(`{"type":"nonsense"}`), nil).Once()

	ann.consume(context.Background())

	expect[protocol.ChallengeResponse](t, ann, protocol.ChallengeMessageType, 1)
	expect[protocol.ChallengeResponse](t, bob, protocol.ChallengeMessageType, 0)
}

func TestHandleUnknownEnds(t *testing.T) {
	reset(t)
	u := newTester(t, "ann")

	assert.True(t, u.handle(context.Background(), protocol.Envelope{Type: "nonsense"}))
}

func TestDeregister(t *testing.T) {
	reset(t)
	u := newTester(t, "ann")
	u.conn.EXPECT().Close(websocket.StatusNormalClosure, "client de-registered").Return(nil)

	assert.True(t, u.handle(context.Background(), protocol.Envelope{Type: protocol.DeregisterMessageType}))

	_, ok := store.Get(u.Info.ID)
	assert.False(t, ok)
}
