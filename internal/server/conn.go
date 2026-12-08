package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/jamieyoung5/littolchess/internal/protocol"
)

const (
	publisherQueueSize = 10
	writeTimeout       = 3 * time.Second
)

var buffers = sync.Pool{
	New: func() any { return new(bytes.Buffer) },
}

// read reads one message from c into msg.
func read(ctx context.Context, c *websocket.Conn, msg *protocol.Envelope) error {
	_, r, err := c.Reader(ctx)
	if err != nil {
		return err
	}

	b := buffers.Get().(*bytes.Buffer)
	b.Reset()
	defer buffers.Put(b)

	if _, err := b.ReadFrom(r); err != nil {
		return err
	}

	if err := json.Unmarshal(b.Bytes(), msg); err != nil {
		return fmt.Errorf("failed to unmarshal JSON: %w", err)
	}

	return nil
}

// startPublisher writes everything sent on the returned queue to c, so only
// one goroutine ever writes to the connection.
func startPublisher(ctx context.Context, c *websocket.Conn) chan<- any {
	queue := make(chan any, publisherQueueSize)
	go publish(ctx, c, queue)

	return queue
}

func publish(ctx context.Context, c *websocket.Conn, queue <-chan any) {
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

func write(ctx context.Context, c *websocket.Conn, msg any) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()

	return wsjson.Write(ctx, c, msg)
}
