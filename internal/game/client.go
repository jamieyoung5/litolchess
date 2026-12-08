package game

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/jamieyoung5/stgui"
	"github.com/jamieyoung5/stgui/events"
	"github.com/jamieyoung5/stgui/widgets"

	"github.com/jamieyoung5/littolchess/internal/protocol"
)

// version is sent when registering. The server allows up to 6 characters.
const version = "0.1"

// joinTimeout covers dialling and registering.
const joinTimeout = 5 * time.Second

// update is a change to the screen from the connection. It runs on the event
// loop, where widgets are safe to touch.
type update struct {
	events.Msg
	apply func()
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

	screen, users := lobby(name, func() { leave(c) })
	go listen(c, id, users, send)

	return stgui.Push(screen), nil
}

// register signs in as name and returns the id the server gave us.
func register(ctx context.Context, c *websocket.Conn, name string) (string, error) {
	payload, err := json.Marshal(protocol.RegisterRequest{Name: name, ClientVersion: version})
	if err != nil {
		return "", err
	}

	err = wsjson.Write(ctx, c, protocol.Envelope{Type: protocol.RegisterMessageType, Payload: payload})
	if err != nil {
		return "", errors.New("couldn't register")
	}

	var resp protocol.RegisterResponse
	if err := wsjson.Read(ctx, c, &resp); err != nil {
		var closed websocket.CloseError
		if errors.As(err, &closed) {
			return "", fmt.Errorf("refused: %s", closed.Reason)
		}
		return "", errors.New("no reply from server")
	}

	return resp.ID, nil
}

// listen keeps the users list up to date until the connection drops.
func listen(c *websocket.Conn, id string, users *widgets.Label, send func(events.Event)) {
	for {
		var msg protocol.Envelope
		if err := wsjson.Read(context.Background(), c, &msg); err != nil {
			send(update{apply: func() { users.Text = "disconnected" }})
			return
		}

		if msg.Type != protocol.UsersMessageType {
			continue
		}

		var online []protocol.UserInfo
		if err := json.Unmarshal(msg.Payload, &online); err != nil {
			continue
		}

		text := others(online, id)
		send(update{apply: func() { users.Text = text }})
	}
}

// others lists everyone online but us, one per line. A name that's taken more
// than once gets its display id after it.
func others(online []protocol.UserInfo, id string) string {
	taken := make(map[string]int)
	for _, u := range online {
		taken[u.Name]++
	}

	var names []string
	for _, u := range online {
		if u.ID.String() == id {
			continue
		}

		if taken[u.Name] > 1 {
			names = append(names, u.Name+" #"+u.DisplayID)
		} else {
			names = append(names, u.Name)
		}
	}

	if len(names) == 0 {
		return "nobody else is here"
	}

	return strings.Join(names, "\n")
}

// leave deregisters and closes the connection.
func leave(c *websocket.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	_ = wsjson.Write(ctx, c, protocol.Envelope{Type: protocol.DeregisterMessageType})
	_ = c.Close(websocket.StatusNormalClosure, "")
}
