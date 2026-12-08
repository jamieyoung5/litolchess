package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
	"uuid"

	"github.com/coder/websocket"
	"go.uber.org/zap"
)

const (
	registrationTimeout = 5 * time.Second
)

type MessageType string

const (
	RegisterMessageType   MessageType = "register"
	DeregisterMessageType MessageType = "deregister"
	UsersMessageType      MessageType = "users"
	ErrorMessageType      MessageType = "error"
)

const (
	StatusRegistrationTimeout websocket.StatusCode = 4001
	StatusInvalidRegistration websocket.StatusCode = 4002
	StatusResponseTimeout     websocket.StatusCode = 4003
	StatusInvalidMessage      websocket.StatusCode = 4004
)

type RegisterRequest struct {
	Name          string `json:"name"`
	ClientVersion string `json:"client_version"`
}

func (rr RegisterRequest) validate() error {
	if rr.Name == "" {
		return errors.New("name must not be empty")
	}

	if len(rr.Name) > 24 {
		return errors.New("name max length is 24")
	}

	if rr.ClientVersion == "" {
		return errors.New("client version must not be empty")
	}

	if len(rr.ClientVersion) > 6 {
		return errors.New("invalid client version")
	}

	return nil
}

type RegisterResponse struct {
	ID string `json:"id"`
}

type Envelope struct {
	Type    MessageType     `json:"type"`
	ID      int             `json:"id"`
	Payload json.RawMessage `json:"payload"`
}

func Route(log *zap.Logger) *http.ServeMux {
	mux := http.NewServeMux()

	mux.HandleFunc("/ws", handleClientConn(log))

	return mux
}

func handleClientConn(log *zap.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()

		ctx := r.Context()
		writeQueue := BeginPublisher(ctx, c)

		user := &User{
			Id:   uuid.New(),
			conn: c,
			send: writeQueue,
		}
		defer func() {
			store.Remove(user.Id)
			broadcastUsers()
		}()

		consume(ctx, log, user)
	}

}

func consume(ctx context.Context, log *zap.Logger, user *User) {

	// wait for a register message
	err := register(ctx, user)
	if err != nil {
		code := StatusInvalidRegistration
		if errors.Is(err, context.DeadlineExceeded) {
			code = StatusRegistrationTimeout
		}

		_ = user.conn.Close(code, err.Error())
		return
	}

	log = log.With(zap.String("id", user.Id.String()), zap.String("name", user.Name))
	log.Info("user registered")
	broadcastUsers()

	for {
		// parse
		var msg Envelope
		if err := read(ctx, user.conn, &msg); err != nil {
			// the client hung up without deregistering
			if websocket.CloseStatus(err) != -1 {
				log.Info("user disconnected")
				return
			}

			_ = user.conn.Close(StatusInvalidMessage, "malformed message")
			return
		}

		// process
		var resp Envelope
		switch msg.Type {
		case DeregisterMessageType:
			store.Remove(user.Id)
			log.Info("user deregistered")

			code := websocket.StatusNormalClosure
			_ = user.conn.Close(code, "client de-registered")
			return
		default:
			continue
		}

		respCtx, cancel := context.WithTimeout(ctx, time.Second*5)
		defer cancel()
		// respond
		select {
		case user.send <- resp:
			// TODO: log here
			continue
		case <-respCtx.Done():
			_ = user.conn.Close(StatusResponseTimeout, ctx.Err().Error())
			return
		}
	}
}

func register(ctx context.Context, user *User) error {
	// this will handle other messages like de-register
	regCtx, cancel := context.WithTimeout(ctx, registrationTimeout)
	defer cancel()

	var msg Envelope
	if err := read(regCtx, user.conn, &msg); err != nil {
		return errors.New("malformed message")
	}

	if msg.Type != RegisterMessageType {
		return fmt.Errorf("expected registration, got %s", msg.Type)
	}

	var request RegisterRequest
	if err := json.Unmarshal(msg.Payload, &request); err != nil {
		return errors.New("malformed message payload")
	}

	if err := request.validate(); err != nil {
		return err
	}

	user.Name = request.Name
	user.Client = &Client{
		Version: request.ClientVersion,
	}
	store.Set(user.Id, user)

	response := &RegisterResponse{
		ID: user.Id.String(),
	}
	select {
	case user.send <- response:
		return nil
	case <-regCtx.Done():
		return regCtx.Err()
	default:
		return errors.New("failed to send response")
	}
}

func read(ctx context.Context, c *websocket.Conn, v *Envelope) error {
	_, r, err := c.Reader(ctx)
	if err != nil {
		return err
	}

	b := bpool.Get()
	defer bpool.Put(b)

	_, err = b.ReadFrom(r)
	if err != nil {
		return err
	}

	err = json.Unmarshal(b.Bytes(), v)
	if err != nil {
		return fmt.Errorf("failed to unmarshal JSON: %w", err)
	}

	return nil
}
