package server

import (
	"context"
	"time"

	"github.com/coder/websocket"

	"github.com/jamieyoung5/littolchess/internal/protocol"
)

const (
	publisherQueueSize = 10
	writeTimeout       = 3 * time.Second
)

// startPublisher writes everything sent on the returned queue to c, so only
// one goroutine ever writes to the connection.
func startPublisher(ctx context.Context, c protocol.Conn) chan<- any {
	queue := make(chan any, publisherQueueSize)
	go publish(ctx, c, queue)

	return queue
}

func publish(ctx context.Context, c protocol.Conn, queue <-chan any) {
	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-queue:
			if err := write(ctx, c, msg); err != nil {
				_ = c.Close(websocket.StatusInternalError, err.Error())
				return
			}
		}
	}
}

func write(ctx context.Context, c protocol.Conn, msg any) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()

	return protocol.Write(ctx, c, msg)
}
