package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jamieyoung5/litolchess/protocol"
)

const registrationTimeout = 5 * time.Second

// register waits for the user to sign in and adds them to the store.
func register(ctx context.Context, u *User) error {
	ctx, cancel := context.WithTimeout(ctx, registrationTimeout)
	defer cancel()

	var msg protocol.Envelope
	if err := protocol.Read(ctx, u.conn, &msg); err != nil {
		return errors.New("malformed message")
	}

	if msg.Type != protocol.RegisterMessageType {
		return fmt.Errorf("expected registration, got %s", msg.Type)
	}

	var req protocol.RegisterRequest
	if err := json.Unmarshal(msg.Payload, &req); err != nil {
		return errors.New("malformed message payload")
	}

	if err := validate(req); err != nil {
		return err
	}

	u.Info.Name = req.Name
	u.Info.DisplayID = u.Info.ID.String()[:4]
	u.Client = &Client{Version: req.ClientVersion}
	store.Set(u.Info.ID, u)
	back(u.Info.ID)

	resp := protocol.RegisterResponse{ID: u.Info.ID.String()}
	for _, g := range gamesOf(u.Info.ID) {
		resp.Games = append(resp.Games, g.resume(u.Info.ID))
	}
	for _, c := range challengesOf(u.Info.ID) {
		resp.Challenges = append(resp.Challenges, protocol.Challenge{
			User:  c.other(u.Info.ID),
			Sent:  c.From.ID == u.Info.ID,
			Limit: c.Limit,
		})
	}

	return u.send(ctx, resp)
}

func validate(req protocol.RegisterRequest) error {
	if req.Name == "" {
		return errors.New("name must not be empty")
	}

	if len(req.Name) > 24 {
		return errors.New("name max length is 24")
	}

	if req.ClientVersion == "" {
		return errors.New("client version must not be empty")
	}

	if len(req.ClientVersion) > 6 {
		return errors.New("invalid client version")
	}

	return nil
}
