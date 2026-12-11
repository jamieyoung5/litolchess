package game

import (
	"context"
	"encoding/json"
	"maps"
	"time"
	"uuid"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/jamieyoung5/stgui"
	"github.com/jamieyoung5/stgui/events"
	"github.com/jamieyoung5/stgui/widgets"

	"github.com/jamieyoung5/littolchess/internal/chess"
	"github.com/jamieyoung5/littolchess/internal/protocol"
)

const (
	writeTimeout = time.Second

	// statusFor is how long a status message stays up.
	statusFor = 5 * time.Second
)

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
	// games are the boards we're playing on, by opponent.
	games map[uuid.UUID]*Board
	// lastID numbers our requests, so replies can be told from notices.
	lastID int

	screen  *stgui.Screen
	players *stgui.Grid
	status  *widgets.Label
	// said counts status messages, so an old one's timer leaves a newer one up.
	said int

	send func(events.Event)
}

func newLobby(c *websocket.Conn, id uuid.UUID, name string, send func(events.Event)) *lobby {
	l := &lobby{
		conn:     c,
		id:       id,
		send:     send,
		sent:     make(map[uuid.UUID]bool),
		received: make(map[uuid.UUID]bool),
		games:    make(map[uuid.UUID]*Board),
		players:  stgui.NewGrid(nil, &stgui.GridStyle{VerticalDivider: " ", SelectedStyle: stgui.StyleReverse}),
		status:   widgets.NewLabel(""),
	}

	options := widgets.NewContainer(l.players).OnKey(quit)
	l.screen = stgui.NewScreen(options.Focus(0, 0),
		stgui.Row(widgets.NewLabel("littolchess")),
		stgui.Row(widgets.NewLabel("connected as "+name)),
		stgui.Row(widgets.NewLabel("online:")),
		stgui.Row(options),
		stgui.Row(l.status),
		stgui.Row(widgets.NewLabel("enter: choose   q: quit")),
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
		name := u.Name
		if taken[u.Name] > 1 {
			name += " #" + u.DisplayID
		}

		rows = append(rows, append([]any{widgets.NewLabel(name)}, l.actions(u.ID)...))
	}
	if len(rows) == 0 {
		rows = append(rows, []any{widgets.NewLabel("nobody else is here")})
	}
	rows = append(rows, []any{widgets.NewActionButton("leave", func() stgui.Action {
		leave(l.conn)
		return stgui.Close()
	})})

	l.players.Refresh(rows)

	cols, _ := l.players.Size()
	cursor := l.screen.Cursor
	cursor.MoveTo(max(0, min(cursor.Row, len(rows)-1)), max(0, min(cursor.Col, cols-1)))
}

// actions are what can be done about a player, given what's between us.
func (l *lobby) actions(id uuid.UUID) []any {
	button := func(label string, do func()) any {
		return widgets.NewActionButton(label, func() stgui.Action {
			do()
			return stgui.Stay()
		})
	}

	if board, ok := l.games[id]; ok {
		turn := "their move"
		if board.ourTurn() {
			turn = "your move"
		}

		return []any{
			widgets.NewActionButton("play", func() stgui.Action {
				return stgui.Push(board.Screen())
			}),
			widgets.NewLabel("as " + board.online.side.String() + ", " + turn),
		}
	}

	switch {
	case l.received[id]:
		return []any{
			button("accept", func() { l.settle(id, true) }),
			button("reject", func() { l.settle(id, false) }),
		}
	case l.sent[id]:
		return []any{
			widgets.NewLabel("challenged"),
			button("cancel", func() { l.settle(id, false) }),
		}
	}

	return []any{button("challenge", func() { l.challenge(id) })}
}

func (l *lobby) challenge(to uuid.UUID) {
	l.request(protocol.ChallengeMessageType, protocol.ChallengeRequest{ID: to})
}

// settle accepts or rejects a challenge from them, or withdraws ours.
func (l *lobby) settle(with uuid.UUID, accepted bool) {
	l.request(protocol.ChallengeSettleMessageType, protocol.ChallengeSettleRequest{UserID: with, Accepted: accepted})
}

// request sends v to the server under a new id.
func (l *lobby) request(t protocol.MessageType, v any) {
	l.say("")
	l.lastID++

	payload, err := json.Marshal(v)
	if err != nil {
		l.say("couldn't send")
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()

	msg := protocol.Envelope{Type: t, ID: l.lastID, Payload: payload}
	if err := wsjson.Write(ctx, l.conn, msg); err != nil {
		l.say("couldn't send")
	}
}

// say shows text in the status for a while.
func (l *lobby) say(text string) {
	l.said++
	l.status.Text = text

	if text == "" {
		return
	}

	said := l.said
	time.AfterFunc(statusFor, func() {
		l.send(update{apply: func() {
			if l.said == said {
				l.status.Text = ""
			}
		}})
	})
}

// newGame sets up the board for a game against them, playing side.
func (l *lobby) newGame(with uuid.UUID, side chess.Side) {
	l.games[with] = newOnlineBoard(side,
		func(m chess.Move) {
			l.request(protocol.MoveMessageType, protocol.Move{UserID: with, Move: m})
		},
		func() {
			l.request(protocol.ResignMessageType, protocol.Resign{UserID: with})
		},
	)
}

// moved plays a move the server accepted in the game against them.
func (l *lobby) moved(m protocol.Move) {
	if board, ok := l.games[m.UserID]; ok {
		board.receive(m.Move)
		l.refresh()
	}
}

// gameOver ends the game against them.
func (l *lobby) gameOver(over protocol.GameOver) {
	board, ok := l.games[over.UserID]
	if !ok {
		return
	}

	winner, _ := chess.ParseSide(over.Winner)
	board.stop(over.Reason, winner)
	delete(l.games, over.UserID)

	result := "draw"
	if winner != 0 {
		result = winner.String() + " wins"
	}
	l.say("game with " + l.name(over.UserID) + " over: " + over.Reason + ", " + result)
	l.refresh()
}

// listen hands server messages to the event loop until the connection drops.
func (l *lobby) listen() {
	send := l.send

	for {
		var msg protocol.Envelope
		if err := wsjson.Read(context.Background(), l.conn, &msg); err != nil {
			send(update{apply: func() {
				l.said++
				l.status.Text = "disconnected"
			}})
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
		case protocol.MoveMessageType:
			var m protocol.Move
			if json.Unmarshal(msg.Payload, &m) == nil {
				send(update{apply: func() { l.moved(m) }})
			}
		case protocol.GameOverMessageType:
			var over protocol.GameOver
			if json.Unmarshal(msg.Payload, &over) == nil {
				send(update{apply: func() { l.gameOver(over) }})
			}
		case protocol.ErrorMessageType:
			var e protocol.Error
			if json.Unmarshal(msg.Payload, &e) == nil {
				send(update{apply: func() { l.say(e.Message) }})
			}
		}
	}
}

// setOnline takes the new list of who's online, forgetting anything to do
// with those who left.
func (l *lobby) setOnline(online []protocol.UserInfo) {
	here := make(map[uuid.UUID]bool)

	l.online = l.online[:0]
	for _, u := range online {
		if u.ID != l.id {
			l.online = append(l.online, u)
			here[u.ID] = true
		}
	}

	for _, m := range []map[uuid.UUID]bool{l.sent, l.received} {
		maps.DeleteFunc(m, func(id uuid.UUID, _ bool) bool { return !here[id] })
	}

	// The server ends their games too, but its notice can't be relied on to
	// get through.
	for id, board := range l.games {
		if !here[id] {
			board.stop("opponent left", board.online.side)
			delete(l.games, id)
		}
	}

	l.refresh()
}

// challenged applies a challenge update. A non-zero id is the reply to one of
// our requests, zero is a notice from the server.
func (l *lobby) challenged(id int, resp protocol.ChallengeResponse) {
	who := resp.UserID
	sent, received := l.sent[who], l.received[who]

	switch resp.Status {
	case protocol.PendingChallengeStatus:
		if id != 0 {
			l.sent[who] = true
		} else {
			l.received[who] = true
		}

	case protocol.AcceptedChallengeStatus:
		delete(l.sent, who)
		delete(l.received, who)

		side, ok := chess.ParseSide(resp.Side)
		if !ok {
			l.say("server sent a game with no side")
			break
		}
		l.newGame(who, side)
		l.say("playing " + l.name(who) + " as " + side.String())

	case protocol.RejectedChallengeStatus:
		delete(l.sent, who)
		delete(l.received, who)

		switch {
		case resp.Context == protocol.RejectedUnavailable && id != 0:
			l.say(l.name(who) + " isn't available")
		case resp.Context == protocol.RejectedUser && id == 0 && sent:
			l.say(l.name(who) + " declined")
		case resp.Context == protocol.RejectedUser && id == 0 && received:
			l.say(l.name(who) + " withdrew")
		}
	}

	l.refresh()
}

// name is what to call a player in the status.
func (l *lobby) name(id uuid.UUID) string {
	for _, u := range l.online {
		if u.ID == id {
			return u.Name
		}
	}

	return "that player"
}
