package client

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/coder/websocket"
	"github.com/jamieyoung5/stgui"
	"github.com/jamieyoung5/stgui/events"
	"github.com/jamieyoung5/stgui/widgets"

	"github.com/jamieyoung5/litolchess/internal/chess"
	"github.com/jamieyoung5/litolchess/protocol"
)

const writeTimeout = time.Second

// statusFor is how long a status message stays up.
var statusFor = 5 * time.Second

// lobby is where you wait once connected, and challenge the others online.
// Everything but listen runs on the event loop.
type lobby struct {
	conn protocol.Conn
	id   uuid.UUID

	// lost is set once the connection has gone.
	lost bool
	// reconnect joins the same server again.
	reconnect func() (stgui.Action, error)

	// online is everyone but us.
	online []protocol.UserInfo
	// sent and received are the challenges waiting on them and on us, with
	// the time each asks for.
	sent     map[uuid.UUID]time.Duration
	received map[uuid.UUID]time.Duration
	// games are the boards we're playing on, by opponent, and order is the
	// order they were started in, for flipping between them.
	games map[uuid.UUID]*Board
	order []uuid.UUID
	// names are the names of our opponents, who may have gone offline.
	names map[uuid.UUID]string
	// lastID numbers our requests, so replies can be told from notices.
	lastID int

	screen  *stgui.Screen
	heading *widgets.Label
	players *stgui.Grid
	// status is shown on the lobby and on every game.
	status *widgets.Label
	// said counts status messages, so an old one's timer leaves a newer one up.
	said int

	send func(events.Event)
}

func newLobby(c protocol.Conn, id uuid.UUID, name, addr string, send func(events.Event)) *lobby {
	l := &lobby{
		conn:     c,
		id:       id,
		send:     send,
		sent:     make(map[uuid.UUID]time.Duration),
		received: make(map[uuid.UUID]time.Duration),
		games:    make(map[uuid.UUID]*Board),
		names:    make(map[uuid.UUID]string),
		heading:  widgets.NewLabel("online:"),
		players:  stgui.NewGrid(nil, &stgui.GridStyle{VerticalDivider: " ", SelectedStyle: stgui.StyleReverse}),
		status:   widgets.NewLabel(""),
	}

	options := widgets.NewContainer(l.players).OnKey(quit)
	l.screen = stgui.NewScreen(options.Focus(0, 0),
		stgui.Row(widgets.NewLabel("litolchess")),
		stgui.Row(widgets.NewLabel("you are "+name+" "+tag(id)+" on "+addr)),
		stgui.Row(l.heading),
		stgui.Row(options),
		stgui.Row(l.status),
		stgui.Row(widgets.NewLabel("enter: choose   q: quit")),
	)
	l.refresh()

	return l
}

// refresh rebuilds the player list and the game headers, keeping the cursor
// on the grid.
func (l *lobby) refresh() {
	rows := l.playerRows()
	if l.lost {
		rows = [][]any{{l.reconnectButton()}}
	}
	rows = append(rows, []any{widgets.NewActionButton("leave", func() stgui.Action {
		leave(l.conn)
		return stgui.Close()
	})})

	l.players.Refresh(rows)

	cols, _ := l.players.Size()
	cursor := l.screen.Cursor
	cursor.MoveTo(max(0, min(cursor.Row, len(rows)-1)), max(0, min(cursor.Col, cols-1)))

	for i, id := range l.order {
		board := l.games[id]
		board.online.header.Text = fmt.Sprintf("vs %s, %s   game %d of %d",
			l.name(id), timeControlName(board.clock.limit), i+1, len(l.order))
	}
}

// playerRows are the players online, and those away who we have a game or
// challenge with.
func (l *lobby) playerRows() [][]any {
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

		rows = append(rows, append([]any{widgets.NewLabel(name)}, l.actions(u)...))
	}
	for _, id := range l.away() {
		rows = append(rows, append([]any{widgets.NewLabel(l.name(id) + " (away)")}, l.actions(protocol.UserInfo{ID: id})...))
	}
	if len(rows) == 0 {
		rows = append(rows, []any{widgets.NewLabel("nobody else is here")})
	}

	return rows
}

// reconnectButton joins the server again in place of this lobby.
func (l *lobby) reconnectButton() *widgets.Button {
	return widgets.NewActionButton("reconnect", func() stgui.Action {
		action, err := l.reconnect()
		if err != nil {
			l.status.Text = err.Error()
			return stgui.Stay()
		}

		return stgui.Replace(action.Screen())
	})
}

// disconnected says why the connection went, and leaves only reconnecting.
func (l *lobby) disconnected(err error) {
	closed, _ := errors.AsType[websocket.CloseError](err)

	why := "connection lost"
	if closed.Code == protocol.StatusNewUserConnection {
		why = "signed in elsewhere"
	} else if len(l.games) > 0 {
		why += ", reconnect or forfeit"
	}

	l.say(why)
	l.lost = true
	l.said++ // so it stays up
	l.heading.Text = "disconnected"
	l.refresh()
}

// actions are what can be done about a player, given what's between us.
func (l *lobby) actions(u protocol.UserInfo) []any {
	id := u.ID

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

	if limit, ok := l.received[id]; ok {
		return []any{
			button("accept", func() { l.settle(id, true) }),
			button("reject", func() { l.settle(id, false) }),
			widgets.NewLabel(timeControlName(limit)),
		}
	}

	if limit, ok := l.sent[id]; ok {
		return []any{
			button("cancel", func() { l.settle(id, false) }),
			widgets.NewLabel("challenged, " + timeControlName(limit)),
		}
	}

	return []any{widgets.NewActionButton("challenge", func() stgui.Action {
		return stgui.Push(timeMenu("challenge "+u.Name, "enter: send   b: back   q: quit", func(limit time.Duration) stgui.Action {
			l.challenge(id, limit)
			return stgui.Close()
		}))
	})}
}

func (l *lobby) challenge(to uuid.UUID, limit time.Duration) {
	l.request(protocol.ChallengeMessageType, protocol.ChallengeRequest{ID: to, Limit: limit})
}

// settle accepts or rejects a challenge from them, or withdraws ours.
func (l *lobby) settle(with uuid.UUID, accepted bool) {
	l.request(protocol.ChallengeSettleMessageType, protocol.ChallengeSettleRequest{UserID: with, Accepted: accepted})
}

// request sends v to the server under a new id.
func (l *lobby) request(t protocol.MessageType, v any) {
	if l.lost {
		return
	}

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
	if err := protocol.Write(ctx, l.conn, msg); err != nil {
		l.say("couldn't send")
	}
}

// say shows text in the status for a while. Once disconnected, the reason
// stays up instead.
func (l *lobby) say(text string) {
	if l.lost {
		return
	}

	l.said++
	l.status.Text = text

	if text == "" {
		return
	}

	said := l.said
	time.AfterFunc(statusFor, func() {
		l.send(quietly(func() {
			if l.said == said {
				l.status.Text = ""
			}
		}))
	})
}

// newGame sets up the board for a game against them.
func (l *lobby) newGame(with uuid.UUID, side chess.Side, limit time.Duration) *Board {
	board := newOnlineBoard(limit, &online{
		side: side,
		move: func(m chess.Move) {
			l.request(protocol.MoveMessageType, protocol.Move{UserID: with, Move: protocol.Ply(m)})
		},
		resign: func() {
			l.request(protocol.ResignMessageType, protocol.Resign{UserID: with})
		},
		draw: func() {
			l.request(protocol.DrawMessageType, protocol.Draw{UserID: with})
		},
		takeback: func() {
			l.request(protocol.TakebackMessageType, protocol.Takeback{UserID: with})
		},
		flip: func(step int) stgui.Action {
			return l.flip(with, step)
		},
		header: widgets.NewLabel(""),
		notice: l.status,
	})

	l.games[with] = board
	l.order = append(l.order, with)
	l.remember(with)

	return board
}

// flip goes from the game against one player to another game, step places
// along.
func (l *lobby) flip(from uuid.UUID, step int) stgui.Action {
	if len(l.order) == 0 {
		return stgui.Close()
	}

	// A game that's over has left the order, so flipping from it starts at
	// the first.
	i := slices.Index(l.order, from)
	if i < 0 {
		i, step = 0, 0
	}

	next := l.order[((i+step)%len(l.order)+len(l.order))%len(l.order)]
	if next == from {
		l.say("no other games")
		return stgui.Stay()
	}

	return stgui.Replace(l.games[next].Screen())
}

// endGame forgets the game against them, once its board has been stopped.
func (l *lobby) endGame(with uuid.UUID) {
	delete(l.games, with)
	l.order = slices.DeleteFunc(l.order, func(id uuid.UUID) bool { return id == with })
}

// listen hands server messages to the event loop until the connection drops.
// While it runs, the clocks of our games tick.
func (l *lobby) listen() {
	send := l.send

	done := make(chan struct{})
	defer close(done)
	go l.tick(done)

	for {
		var msg protocol.Envelope
		if err := protocol.Read(context.Background(), l.conn, &msg); err != nil {
			send(quietly(func() { l.disconnected(err) }))
			return
		}

		switch msg.Type {
		case protocol.UsersMessageType:
			var online []protocol.UserInfo
			if json.Unmarshal(msg.Payload, &online) == nil {
				send(quietly(func() { l.setOnline(online) }))
			}
		case protocol.ChallengeMessageType:
			var resp protocol.ChallengeResponse
			if json.Unmarshal(msg.Payload, &resp) == nil {
				send(update{apply: func() stgui.Action { return l.challenged(msg.ID, resp) }})
			}
		case protocol.MoveMessageType:
			var m protocol.Move
			if json.Unmarshal(msg.Payload, &m) == nil {
				send(quietly(func() { l.moved(m) }))
			}
		case protocol.DrawMessageType:
			var d protocol.Draw
			if json.Unmarshal(msg.Payload, &d) == nil {
				send(quietly(func() { l.offered(msg.ID, d.UserID, "draw") }))
			}
		case protocol.TakebackMessageType:
			var t protocol.Takeback
			if json.Unmarshal(msg.Payload, &t) == nil {
				send(quietly(func() { l.tookBack(msg.ID, t) }))
			}
		case protocol.GameOverMessageType:
			var over protocol.GameOver
			if json.Unmarshal(msg.Payload, &over) == nil {
				send(quietly(func() { l.gameOver(over) }))
			}
		case protocol.ErrorMessageType:
			var e protocol.Error
			if json.Unmarshal(msg.Payload, &e) == nil {
				send(quietly(func() { l.say(e.Message) }))
			}
		}
	}
}

// tick runs the clocks of our games once a second until done.
func (l *lobby) tick(done <-chan struct{}) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			l.send(quietly(func() {
				for _, board := range l.games {
					board.Tick(time.Second)
				}
			}))
		}
	}
}

// setOnline takes the new list of who's online, forgetting anything to do
// with those who left.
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
// our requests, zero is a notice from the server. Accepting a challenge takes
// us to the game.
func (l *lobby) challenged(id int, resp protocol.ChallengeResponse) stgui.Action {
	who := resp.UserID
	_, sent := l.sent[who]
	_, received := l.received[who]
	action := stgui.Stay()

	switch resp.Status {
	case protocol.PendingChallengeStatus:
		l.remember(who)
		if id != 0 {
			l.sent[who] = resp.Limit
		} else {
			l.received[who] = resp.Limit
			l.say(l.name(who) + " challenges you, " + timeControlName(resp.Limit))
		}

	case protocol.AcceptedChallengeStatus:
		delete(l.sent, who)
		delete(l.received, who)

		side, ok := chess.ParseSide(resp.Side)
		if !ok {
			l.say("server sent a game with no side")
			break
		}

		board := l.newGame(who, side, resp.Limit)
		if id != 0 {
			action = stgui.Push(board.Screen())
		} else {
			l.say(l.name(who) + " accepted, you play " + side.String())
		}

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
	return action
}

// moved plays a move the server accepted.
func (l *lobby) moved(m protocol.Move) {
	board, ok := l.games[m.UserID]
	if !ok {
		return
	}

	board.receive(chess.Move(m.Move))
	if m.Clock != nil {
		board.setClock(m.Clock.White, m.Clock.Black)
	}

	l.refresh()
}

// offered shows a draw or takeback being asked for, by us if it's the reply
// to our request.
func (l *lobby) offered(id int, with uuid.UUID, what string) {
	board, ok := l.games[with]
	if !ok {
		return
	}

	side := board.online.side
	if id == 0 {
		side = side.Other()
		l.say(l.name(with) + " asks for a " + what)
	}

	// The board clears a draw offer the same way the server does, when the
	// side asked makes a move instead.
	if what == "draw" {
		board.offer = side
	}

	board.offered(what, side)
}

// tookBack shows a takeback being asked for, or plays one that was agreed.
func (l *lobby) tookBack(id int, t protocol.Takeback) {
	board, ok := l.games[t.UserID]
	if !ok {
		return
	}

	if t.Undone == 0 {
		l.offered(id, t.UserID, "takeback")
		return
	}

	board.takeBack(t.Undone)
	if t.Clock != nil {
		board.setClock(t.Clock.White, t.Clock.Black)
	}

	l.refresh()
}

// gameOver ends the game against them.
func (l *lobby) gameOver(over protocol.GameOver) {
	board, ok := l.games[over.UserID]
	if !ok {
		return
	}

	winner, _ := chess.ParseSide(over.Winner)
	board.stop(over.Reason, winner)
	l.endGame(over.UserID)

	result := "draw"
	if winner != 0 {
		result = winner.String() + " wins"
	}
	l.say("game with " + l.name(over.UserID) + " over: " + over.Reason + ", " + result)
	l.refresh()
}

// name is what to call a player in the status.
func (l *lobby) name(id uuid.UUID) string {
	for _, u := range l.online {
		if u.ID == id {
			return u.Name
		}
	}

	if name, ok := l.names[id]; ok {
		return name
	}

	return "that player"
}

func (l *lobby) isOnline(id uuid.UUID) bool {
	return slices.ContainsFunc(l.online, func(u protocol.UserInfo) bool { return u.ID == id })
}

// remember keeps the name of a player we have a game or challenge with, for
// if they go offline.
func (l *lobby) remember(id uuid.UUID) {
	if l.isOnline(id) {
		l.names[id] = l.name(id)
	}
}

// away are the players we have games or challenges with who are offline: our
// opponents in the order we started playing, then the rest by name.
func (l *lobby) away() []uuid.UUID {
	var ids []uuid.UUID
	for _, id := range l.order {
		if !l.isOnline(id) {
			ids = append(ids, id)
		}
	}

	var challengers []uuid.UUID
	for _, m := range []map[uuid.UUID]time.Duration{l.sent, l.received} {
		for id := range m {
			if !l.isOnline(id) && l.games[id] == nil && !slices.Contains(challengers, id) {
				challengers = append(challengers, id)
			}
		}
	}
	slices.SortFunc(challengers, func(a, b uuid.UUID) int { return cmp.Compare(l.name(a), l.name(b)) })

	return append(ids, challengers...)
}

// resume picks up the games and challenges we left on the server.
func (l *lobby) resume(welcome protocol.RegisterResponse) {
	for _, c := range welcome.Challenges {
		l.names[c.User.ID] = c.User.Name
		if c.Sent {
			l.sent[c.User.ID] = c.Limit
		} else {
			l.received[c.User.ID] = c.Limit
		}
	}

	for _, g := range welcome.Games {
		side, ok := chess.ParseSide(g.Side)
		if !ok {
			continue
		}

		l.names[g.Opponent.ID] = g.Opponent.Name
		board := l.newGame(g.Opponent.ID, side, g.Limit)
		for _, m := range g.Moves {
			board.receive(chess.Move(m))
		}
		if g.Clock != nil {
			board.setClock(g.Clock.White, g.Clock.Black)
		}
		if offer, ok := chess.ParseSide(g.Offer); ok {
			board.offer = offer
			board.offered("draw", offer)
		}
		if asked, ok := chess.ParseSide(g.Takeback); ok {
			board.offered("takeback", asked)
		}
	}

	var waiting []string
	if n := len(l.games); n > 0 {
		waiting = append(waiting, plural(n, "game")+" in progress")
	}
	if n := len(l.received); n > 0 {
		waiting = append(waiting, plural(n, "challenge")+" to answer")
	}
	if len(waiting) > 0 {
		l.say("you have " + strings.Join(waiting, " and "))
	}
	l.refresh()
}

// plural is n of thing, "a game" or "2 games".
func plural(n int, thing string) string {
	if n == 1 {
		return "a " + thing
	}

	return fmt.Sprintf("%d %ss", n, thing)
}
