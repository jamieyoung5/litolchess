package server

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/jamieyoung5/littolchess/internal/mocks"
)

func TestPublisherWritesInOrder(t *testing.T) {
	conn := mocks.NewMockConn(t)
	wrote := make(chan string, 2)
	conn.EXPECT().Write(mock.Anything, websocket.MessageText, mock.Anything).
		Run(func(_ context.Context, _ websocket.MessageType, p []byte) { wrote <- string(p) }).
		Return(nil)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	queue := startPublisher(ctx, conn)
	queue <- "one"
	queue <- "two"

	for _, want := range []string{`"one"`, `"two"`} {
		select {
		case got := <-wrote:
			require.Equal(t, want, got)
		case <-time.After(wait):
			require.FailNow(t, "nothing written")
		}
	}
}

func TestPublishStopsWithContext(t *testing.T) {
	conn := mocks.NewMockConn(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() {
		publish(ctx, conn, make(chan any))
		close(done)
	}()
	cancel()

	select {
	case <-done:
	case <-time.After(wait):
		require.FailNow(t, "publish didn't stop")
	}
}

func TestPublishClosesOnWriteError(t *testing.T) {
	conn := mocks.NewMockConn(t)
	conn.EXPECT().Write(mock.Anything, mock.Anything, mock.Anything).Return(errors.New("broken"))
	conn.EXPECT().Close(websocket.StatusInternalError, "broken").Return(nil)

	queue := make(chan any, 1)
	queue <- "one"

	publish(context.Background(), conn, queue)
}
