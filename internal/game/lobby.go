package game

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"uuid"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/jamieyoung5/stgui"
	"github.com/jamieyoung5/stgui/events"
	"github.com/jamieyoung5/stgui/widgets"

	"github.com/jamieyoung5/littolchess/internal/protocol"
)

const writeTimeout = time.Second

// lobby is where you wait once connected, and challenge the others online.
// Everything but listen runs on the event loop.
type lobby struct {
	conn *websocket.Conn
	id   uuid.UUID

	// online is everyone but us.
	online []protocol.UserInfo
	// sent and received are the challenges waiting on them and on us.
	sent     map[uuid.UUID]bool
	received map[uuid.UUID]bool
	// lastID numbers our requests, so replies can be told from notices.
	lastID int

	screen  *stgui.Screen
	players *stgui.Grid
	status  *widgets.Label
}

func newLobby(c *websocket.Conn, id uuid.UUID, name string) *lobby {
	l := &lobby{
		conn:     c,
		id:       id,
		sent:     make(map[uuid.UUID]bool),
		received: make(map[uuid.UUID]bool),
		players:  stgui.NewGrid(nil, &stgui.GridStyle{SelectedStyle: stgui.StyleReverse}),
		status:   widgets.NewLabel(""),
	}

	options := widgets.NewContainer(l.players).OnKey(quit)
	l.screen = stgui.NewScreen(options.Focus(0, 0),
		stgui.Row(widgets.NewLabel("littolchess")),
		stgui.Row(widgets.NewLabel("connected as "+name)),
		stgui.Row(widgets.NewLabel("online:")),
		stgui.Row(options),
		stgui.Row(l.status),
		stgui.Row(widgets.NewLabel("enter: challenge   q: quit")),
	)
	l.refresh()

	return l
}

// refresh rebuilds the player list, keeping the cursor on the grid.
func (l *lobby) refresh() {
	taken := make(map[string]int)
	for _, u := range l.online {
		taken[u.Name]++
	}

	var rows [][]any
	for _, u := range l.online {
		rows = append(rows, []any{widgets.NewActionButton(l.describe(u, taken[u.Name] > 1), func() stgui.Action {
			l.challenge(u.ID)
			return stgui.Stay()
		})})
	}
	if len(rows) == 0 {
		rows = append(rows, []any{widgets.NewLabel("nobody else is here")})
	}
	rows = append(rows, []any{widgets.NewActionButton("leave", func() stgui.Action {
		leave(l.conn)
		return stgui.Close()
	})})

	l.players.Refresh(rows)

	cursor := l.screen.Cursor
	cursor.MoveTo(max(0, min(cursor.Row, len(rows)-1)), 0)
}

// describe is a player's row: their name, a display id if the name is taken
// more than once, and any challenge between us.
func (l *lobby) describe(u protocol.UserInfo, ambiguous bool) string {
	parts := []string{u.Name}
	if ambiguous {
		parts[0] += " #" + u.DisplayID
	}
	if l.sent[u.ID] {
		parts = append(parts, "challenged")
	}
	if l.received[u.ID] {
		parts = append(parts, "wants a game")
	}

	return strings.Join(parts, "  ")
}

func (l *lobby) challenge(to uuid.UUID) {
	l.status.Text = ""
	l.lastID++

	payload, err := json.Marshal(protocol.ChallengeRequest{ID: to})
	if err != nil {
		l.status.Text = "couldn't send challenge"
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()

	msg := protocol.Envelope{Type: protocol.ChallengeMessageType, ID: l.lastID, Payload: payload}
	if err := wsjson.Write(ctx, l.conn, msg); err != nil {
		l.status.Text = "couldn't send challenge"
	}
}

// listen hands server messages to the event loop until the connection drops.
func (l *lobby) listen(send func(events.Event)) {
	for {
		var msg protocol.Envelope
		if err := wsjson.Read(context.Background(), l.conn, &msg); err != nil {
			send(update{apply: func() { l.status.Text = "disconnected" }})
			return
		}

		switch msg.Type {
		case protocol.UsersMessageType:
			var online []protocol.UserInfo
			if json.Unmarshal(msg.Payload, &online) == nil {
				send(update{apply: func() { l.setOnline(online) }})
			}
		case protocol.ChallengeMessageType:
			var resp protocol.ChallengeResponse
			if json.Unmarshal(msg.Payload, &resp) == nil {
				send(update{apply: func() { l.challenged(msg.ID, resp) }})
			}
		case protocol.ErrorMessageType:
			var e protocol.Error
			if json.Unmarshal(msg.Payload, &e) == nil {
				send(update{apply: func() { l.status.Text = e.Message }})
			}
		}
	}
}

func (l *lobby) setOnline(online []protocol.UserInfo) {
	l.online = l.online[:0]
	for _, u := range online {
		if u.ID != l.id {
			l.online = append(l.online, u)
		}
	}

	l.refresh()
}

// challenged applies a challenge update. A non-zero id is the reply to one of
// our requests, zero is a notice from the server.
func (l *lobby) challenged(id int, resp protocol.ChallengeResponse) {
	switch resp.Status {
	case protocol.PendingChallengeStatus:
		if id != 0 {
			l.sent[resp.UserID] = true
		} else {
			l.received[resp.UserID] = true
		}
	case protocol.RejectedChallengeStatus:
		delete(l.sent, resp.UserID)
		delete(l.received, resp.UserID)
		if id != 0 {
			l.status.Text = "they're not available"
		}
	}

	l.refresh()
}
