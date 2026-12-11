package protocol_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/jamieyoung5/littolchess/internal/mocks"
	"github.com/jamieyoung5/littolchess/internal/protocol"
)

func TestRead(t *testing.T) {
	c := mocks.NewMockConn(t)
	c.EXPECT().Reader(mock.Anything).Return(websocket.MessageText, strings.NewReader(`{"type":"move","id":3,"payload":{"a":1}}`), nil)

	var msg protocol.Envelope
	require.NoError(t, protocol.Read(context.Background(), c, &msg))

	assert.Equal(t, protocol.MoveMessageType, msg.Type)
	assert.Equal(t, 3, msg.ID)
	assert.JSONEq(t, `{"a":1}`, string(msg.Payload))
}

func TestReadReaderError(t *testing.T) {
	c := mocks.NewMockConn(t)
	want := errors.New("gone")
	c.EXPECT().Reader(mock.Anything).Return(websocket.MessageText, nil, want)

	var msg protocol.Envelope
	assert.ErrorIs(t, protocol.Read(context.Background(), c, &msg), want)
}

func TestReadBodyError(t *testing.T) {
	c := mocks.NewMockConn(t)
	want := errors.New("cut off")
	c.EXPECT().Reader(mock.Anything).Return(websocket.MessageText, iotest.ErrReader(want), nil)

	var msg protocol.Envelope
	assert.ErrorIs(t, protocol.Read(context.Background(), c, &msg), want)
}

func TestReadMalformed(t *testing.T) {
	c := mocks.NewMockConn(t)
	c.EXPECT().Reader(mock.Anything).Return(websocket.MessageText, strings.NewReader(`{`), nil)

	var msg protocol.Envelope
	assert.ErrorContains(t, protocol.Read(context.Background(), c, &msg), "failed to unmarshal JSON")
}

func TestWrite(t *testing.T) {
	c := mocks.NewMockConn(t)
	c.EXPECT().Write(mock.Anything, websocket.MessageText, []byte(`{"id":"abc"}`)).Return(nil)

	require.NoError(t, protocol.Write(context.Background(), c, protocol.RegisterResponse{ID: "abc"}))
}

func TestWriteError(t *testing.T) {
	c := mocks.NewMockConn(t)
	want := errors.New("closed")
	c.EXPECT().Write(mock.Anything, mock.Anything, mock.Anything).Return(want)

	assert.ErrorIs(t, protocol.Write(context.Background(), c, protocol.RegisterResponse{}), want)
}

func TestWriteUnmarshalable(t *testing.T) {
	c := mocks.NewMockConn(t)

	assert.Error(t, protocol.Write(context.Background(), c, make(chan int)))
}
