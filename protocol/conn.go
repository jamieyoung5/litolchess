package protocol

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync"

	"github.com/coder/websocket"
)

// Conn is the part of a websocket connection the client and server use.
type Conn interface {
	Reader(ctx context.Context) (websocket.MessageType, io.Reader, error)
	Write(ctx context.Context, typ websocket.MessageType, p []byte) error
	Close(code websocket.StatusCode, reason string) error
}

var buffers = sync.Pool{
	New: func() any { return new(bytes.Buffer) },
}

// Read reads one JSON message from c into v.
func Read(ctx context.Context, c Conn, v any) error {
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

	if err := json.Unmarshal(b.Bytes(), v); err != nil {
		return fmt.Errorf("failed to unmarshal JSON: %w", err)
	}

	return nil
}

// Write writes v to c as one JSON message.
func Write(ctx context.Context, c Conn, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}

	return c.Write(ctx, websocket.MessageText, b)
}
