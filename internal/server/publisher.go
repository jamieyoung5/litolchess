package server

import (
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"context"
)

const (
	publisherQueueSize = 10
	writeTimeout       = 3 * time.Second
)

func BeginPublisher(ctx context.Context, c *websocket.Conn) chan<- any {
	queue := make(chan any, publisherQueueSize)
	go publisher(ctx, c, queue)

	return queue
}

func publisher(ctx context.Context, c *websocket.Conn, queue <-chan any) {
	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-queue:
			err := write(ctx, c, msg)
			if err != nil {
				c.Close(websocket.StatusInternalError, err.Error())
				return
			}
		}
	}
}

func write(ctx context.Context, c *websocket.Conn, msg any) error {
	writeCtx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()

	err := wsjson.Write(writeCtx, c, msg)
	if err != nil {
		return err
	}

	return nil
}
