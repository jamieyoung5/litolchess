package game

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/jamieyoung5/stgui"
	"github.com/jamieyoung5/stgui/events"

	"github.com/jamieyoung5/littolchess/internal/protocol"
)

// version is sent when registering. The server allows up to 6 characters.
const version = "0.1"

// joinTimeout covers dialling and registering.
const joinTimeout = 5 * time.Second

// update is a change to the screen from the connection. It runs on the event
// loop, where widgets are safe to touch, and says where the app goes next.
type update struct {
	events.Msg
	apply func() stgui.Action
}

// quietly is an update that leaves the app where it is.
func quietly(apply func()) update {
	return update{apply: func() stgui.Action {
		apply()
		return stgui.Stay()
	}}
}

// join connects to the server at addr and registers as name. Server messages
// come back through send.
func join(addr, name string, send func(events.Event)) (stgui.Action, error) {
	ctx, cancel := context.WithTimeout(context.Background(), joinTimeout)
	defer cancel()

	c, _, err := websocket.Dial(ctx, "ws://"+addr+"/ws", nil)
	if err != nil {
		return stgui.Stay(), fmt.Errorf("couldn't reach %s", addr)
	}

	id, err := register(ctx, c, name)
	if err != nil {
		c.CloseNow()
		return stgui.Stay(), err
	}

	l := newLobby(c, id, name, send)
	go l.listen()

	return stgui.Push(l.screen), nil
}

// register signs in as name and returns the id the server gave us.
func register(ctx context.Context, c *websocket.Conn, name string) (uuid.UUID, error) {
	payload, err := json.Marshal(protocol.RegisterRequest{Name: name, ClientVersion: version})
	if err != nil {
		return uuid.Nil(), err
	}

	err = wsjson.Write(ctx, c, protocol.Envelope{Type: protocol.RegisterMessageType, Payload: payload})
	if err != nil {
		return uuid.Nil(), errors.New("couldn't register")
	}

	var resp protocol.RegisterResponse
	if err := wsjson.Read(ctx, c, &resp); err != nil {
		var closed websocket.CloseError
		if errors.As(err, &closed) {
			return uuid.Nil(), fmt.Errorf("refused: %s", closed.Reason)
		}
		return uuid.Nil(), errors.New("no reply from server")
	}

	id, err := uuid.Parse(resp.ID)
	if err != nil {
		return uuid.Nil(), errors.New("bad reply from server")
	}

	return id, nil
}

// leave deregisters and closes the connection.
func leave(c *websocket.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	_ = wsjson.Write(ctx, c, protocol.Envelope{Type: protocol.DeregisterMessageType})
	_ = c.Close(websocket.StatusNormalClosure, "")
}
