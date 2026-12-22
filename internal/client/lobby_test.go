package client

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/coder/websocket"
	"github.com/jamieyoung5/stgui"
	"github.com/jamieyoung5/stgui/events"
	"github.com/jamieyoung5/stgui/widgets"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/jamieyoung5/litolchess/internal/chess"
	"github.com/jamieyoung5/litolchess/internal/mocks"
	"github.com/jamieyoung5/litolchess/protocol"
)

var (
	ann = protocol.UserInfo{ID: uuid.New(), DisplayID: "aaaa", Name: "ann"}
	bob = protocol.UserInfo{ID: uuid.New(), DisplayID: "bbbb", Name: "bob"}
)

// harness is a lobby whose requests land on writes and whose updates land on
// updates.
type harness struct {
	*lobby
	conn    *mocks.MockConn
	writes  chan protocol.Envelope
	updates chan events.Event
}

func newHarness(t *testing.T, online ...protocol.UserInfo) *harness {
	t.Helper()

	h := &harness{
		conn:    mocks.NewMockConn(t),
		writes:  make(chan protocol.Envelope, 32),
		updates: make(chan events.Event, 32),
	}
	h.conn.EXPECT().Write(mock.Anything, websocket.MessageText, mock.Anything).
		Run(func(_ context.Context, _ websocket.MessageType, p []byte) {
			var msg protocol.Envelope
			require.NoError(t, json.Unmarshal(p, &msg))
			h.writes <- msg
		}).
		Return(nil).
		Maybe()

	me := protocol.UserInfo{ID: uuid.New(), Name: "me"}
	h.lobby = newLobby(h.conn, me.ID, me.Name, "a:1", func(e events.Event) { h.updates <- e })
	h.setOnline(append([]protocol.UserInfo{me}, online...))

	return h
}

// wrote is the next request the lobby sent, decoded into v.
func wrote[T any](t *testing.T, h *harness, typ protocol.MessageType) (T, int) {
	t.Helper()

	var v T
	select {
	case msg := <-h.writes:
		require.Equal(t, typ, msg.Type)
		require.NoError(t, json.Unmarshal(msg.Payload, &v))
		return v, msg.ID
	default:
		require.FailNow(t, "nothing sent")
		return v, 0
	}
}

// update waits for the next update and applies it.
func (h *harness) update(t *testing.T) stgui.Action {
	t.Helper()

	select {
	case e := <-h.updates:
		u, ok := e.(update)
		require.True(t, ok, "got %T", e)
		return u.apply()
	case <-time.After(2 * time.Second):
		require.FailNow(t, "no update")
		return stgui.Stay()
	}
}

// button is the button in a row of the player list.
func (h *harness) button(t *testing.T, row, col int) *widgets.Button {
	t.Helper()

	cell := h.players.At(row, col)
	require.NotNil(t, cell)
	b, ok := cell.Child.(*widgets.Button)
	require.True(t, ok, "(%d, %d) is %T", row, col, cell.Child)

	return b
}

// playing starts a game against them, as if they accepted our challenge.
func (h *harness) playing(t *testing.T, with protocol.UserInfo, side chess.Side, limit time.Duration) *Board {
	t.Helper()

	h.challenged(0, protocol.ChallengeResponse{UserID: with.ID, Status: protocol.AcceptedChallengeStatus, Side: side.String(), Limit: limit})
	board, ok := h.games[with.ID]
	require.True(t, ok)

	return board
}

func TestLobbyEmpty(t *testing.T) {
	h := newHarness(t)

	out := h.screen.Render()

	assert.Contains(t, out, "you are me "+tag(h.id)+" on a:1")
	assert.Contains(t, out, "nobody else is here")
	assert.Contains(t, out, "leave")
}

func TestLobbyListsOthers(t *testing.T) {
	h := newHarness(t, ann, bob)

	out := h.screen.Render()

	assert.Contains(t, out, "ann")
	assert.Contains(t, out, "bob")
	assert.NotContains(t, out, "me  ")
	assert.NotContains(t, out, "ann #")
	assert.Len(t, h.online, 2)
}

func TestLobbyTellsSameNamesApart(t *testing.T) {
	other := protocol.UserInfo{ID: uuid.New(), DisplayID: "cccc", Name: "ann"}
	h := newHarness(t, ann, other)

	out := h.screen.Render()

	assert.Contains(t, out, "ann #aaaa")
	assert.Contains(t, out, "ann #cccc")
}

func TestLobbyKeepsCursorOnGrid(t *testing.T) {
	h := newHarness(t, ann, bob)
	h.screen.Cursor.MoveTo(2, 0)

	h.setOnline(nil)

	assert.Equal(t, 1, h.screen.Cursor.Row)
}

func TestLeave(t *testing.T) {
	h := newHarness(t)
	h.conn.EXPECT().Close(websocket.StatusNormalClosure, "").Return(nil)

	assert.Equal(t, "Close", h.button(t, 1, 0).OnActivate().String())
	wrote[json.RawMessage](t, h, protocol.DeregisterMessageType)
}

func TestChallengeButton(t *testing.T) {
	h := newHarness(t, ann)

	action := h.button(t, 0, 1).OnActivate()
	require.Equal(t, "Push", action.String())

	menu := screenOf(t, action)
	assert.Contains(t, menu.Render(), "challenge ann")
	menu.Cursor.MoveTo(1, 0)
	assert.Equal(t, "Close", menu.Cursor.Select(enter).String())

	req, id := wrote[protocol.ChallengeRequest](t, h, protocol.ChallengeMessageType)
	assert.Equal(t, protocol.ChallengeRequest{ID: ann.ID, Limit: timeControls[1]}, req)
	assert.Equal(t, 1, id)
}

func TestRequestsCountUp(t *testing.T) {
	h := newHarness(t, ann)

	h.challenge(ann.ID, 0)
	h.challenge(ann.ID, 0)

	_, first := wrote[protocol.ChallengeRequest](t, h, protocol.ChallengeMessageType)
	_, second := wrote[protocol.ChallengeRequest](t, h, protocol.ChallengeMessageType)
	assert.Equal(t, first+1, second)
}

func TestChallengeSent(t *testing.T) {
	h := newHarness(t, ann)

	action := h.challenged(1, protocol.ChallengeResponse{UserID: ann.ID, Status: protocol.PendingChallengeStatus, Limit: 3 * time.Minute})

	assert.Equal(t, "Stay", action.String())
	assert.Equal(t, 3*time.Minute, h.sent[ann.ID])
	assert.Contains(t, h.screen.Render(), "challenged, 3 min")

	assert.Equal(t, "cancel", h.button(t, 0, 1).Label)
	h.button(t, 0, 1).OnActivate()

	req, _ := wrote[protocol.ChallengeSettleRequest](t, h, protocol.ChallengeSettleMessageType)
	assert.Equal(t, protocol.ChallengeSettleRequest{UserID: ann.ID}, req)
}

func TestChallengeReceived(t *testing.T) {
	h := newHarness(t, ann)

	h.challenged(0, protocol.ChallengeResponse{UserID: ann.ID, Status: protocol.PendingChallengeStatus, Limit: 5 * time.Minute})

	assert.Equal(t, 5*time.Minute, h.received[ann.ID])
	assert.Equal(t, "ann challenges you, 5 min", h.status.Text)
	assert.Contains(t, h.screen.Render(), "5 min")

	assert.Equal(t, "accept", h.button(t, 0, 1).Label)
	h.button(t, 0, 1).OnActivate()
	req, _ := wrote[protocol.ChallengeSettleRequest](t, h, protocol.ChallengeSettleMessageType)
	assert.Equal(t, protocol.ChallengeSettleRequest{UserID: ann.ID, Accepted: true}, req)

	assert.Equal(t, "reject", h.button(t, 0, 2).Label)
	h.button(t, 0, 2).OnActivate()
	req, _ = wrote[protocol.ChallengeSettleRequest](t, h, protocol.ChallengeSettleMessageType)
	assert.Equal(t, protocol.ChallengeSettleRequest{UserID: ann.ID}, req)
}

func TestAcceptingOpensGame(t *testing.T) {
	h := newHarness(t, ann)
	h.challenged(0, protocol.ChallengeResponse{UserID: ann.ID, Status: protocol.PendingChallengeStatus})

	action := h.challenged(2, protocol.ChallengeResponse{UserID: ann.ID, Status: protocol.AcceptedChallengeStatus, Side: "white", Limit: 3 * time.Minute})

	require.Equal(t, "Push", action.String())
	assert.Contains(t, screenOf(t, action).Render(), "vs ann, 3 min   game 1 of 1")

	board := h.games[ann.ID]
	require.NotNil(t, board)
	assert.Equal(t, chess.White, board.online.side)
	assert.Empty(t, h.received)

	assert.Contains(t, h.screen.Render(), "as white, your move")
	assert.Equal(t, "Push", h.button(t, 0, 1).OnActivate().String())
}

func TestOurChallengeAccepted(t *testing.T) {
	h := newHarness(t, ann)
	h.challenged(1, protocol.ChallengeResponse{UserID: ann.ID, Status: protocol.PendingChallengeStatus})

	action := h.challenged(0, protocol.ChallengeResponse{UserID: ann.ID, Status: protocol.AcceptedChallengeStatus, Side: "black"})

	assert.Equal(t, "Stay", action.String())
	assert.Equal(t, "ann accepted, you play black", h.status.Text)
	assert.Empty(t, h.sent)
	assert.Contains(t, h.screen.Render(), "as black, their move")
}

func TestAcceptedWithoutSide(t *testing.T) {
	h := newHarness(t, ann)

	action := h.challenged(0, protocol.ChallengeResponse{UserID: ann.ID, Status: protocol.AcceptedChallengeStatus})

	assert.Equal(t, "Stay", action.String())
	assert.Equal(t, "server sent a game with no side", h.status.Text)
	assert.Empty(t, h.games)
}

func TestChallengeRejected(t *testing.T) {
	for _, tc := range []struct {
		name      string
		sent      bool
		id        int
		reason    protocol.ChallengeRejectedContext
		want      string
		forgotten bool
	}{
		{"unavailable", true, 1, protocol.RejectedUnavailable, "ann isn't available", true},
		{"declined", true, 0, protocol.RejectedUser, "ann declined", true},
		{"withdrew", false, 0, protocol.RejectedUser, "ann withdrew", true},
		{"we answered", false, 2, protocol.RejectedUser, "", true},
	} {
		h := newHarness(t, ann)
		h.challenged(map[bool]int{true: 1, false: 0}[tc.sent], protocol.ChallengeResponse{UserID: ann.ID, Status: protocol.PendingChallengeStatus})
		h.say("")

		h.challenged(tc.id, protocol.ChallengeResponse{UserID: ann.ID, Status: protocol.RejectedChallengeStatus, Context: tc.reason})

		assert.Equal(t, tc.want, h.status.Text, tc.name)
		assert.Empty(t, h.sent, tc.name)
		assert.Empty(t, h.received, tc.name)
	}
}

func TestBoardRequests(t *testing.T) {
	h := newHarness(t, ann)
	board := h.playing(t, ann, chess.White, 0)
	s := board.Screen()

	moves(t, board, s, "e2", "e4")
	m, _ := wrote[protocol.Move](t, h, protocol.MoveMessageType)
	assert.Equal(t, protocol.Move{UserID: ann.ID, Move: protocol.Ply(mv("e2", "e4"))}, m)

	s.Cursor.Select(key('d'))
	d, _ := wrote[protocol.Draw](t, h, protocol.DrawMessageType)
	assert.Equal(t, ann.ID, d.UserID)

	s.Cursor.Select(key('u'))
	tb, _ := wrote[protocol.Takeback](t, h, protocol.TakebackMessageType)
	assert.Equal(t, ann.ID, tb.UserID)

	s.Cursor.Select(key('r'))
	r, _ := wrote[protocol.Resign](t, h, protocol.ResignMessageType)
	assert.Equal(t, ann.ID, r.UserID)
}

func TestMoved(t *testing.T) {
	h := newHarness(t, ann)
	board := h.playing(t, ann, chess.White, time.Minute)

	h.moved(protocol.Move{UserID: ann.ID, Move: protocol.Ply(mv("e2", "e4")), Clock: &protocol.Clock{White: 50 * time.Second, Black: time.Minute}})

	assert.Equal(t, byte('P'), board.Piece(sq("e4")))
	assert.Equal(t, 50*time.Second, board.clock.Left(chess.White))
	assert.Contains(t, h.screen.Render(), "their move")

	h.moved(protocol.Move{UserID: bob.ID, Move: protocol.Ply(mv("e7", "e5"))})
	assert.Equal(t, chess.Black, board.Turn())
}

func TestOfferedByUs(t *testing.T) {
	h := newHarness(t, ann)
	board := h.playing(t, ann, chess.White, 0)
	h.say("")

	h.offered(3, ann.ID, "draw")

	assert.Contains(t, board.status.Text, "you asked for a draw")
	assert.Equal(t, chess.White, board.offer)
	assert.Empty(t, h.status.Text)
}

func TestOfferedByThem(t *testing.T) {
	h := newHarness(t, ann)
	board := h.playing(t, ann, chess.White, 0)

	h.offered(0, ann.ID, "draw")

	assert.Contains(t, board.status.Text, "black asks for a draw")
	assert.Equal(t, chess.Black, board.offer)
	assert.Equal(t, "ann asks for a draw", h.status.Text)

	h.offered(0, bob.ID, "draw")
	assert.Equal(t, "ann asks for a draw", h.status.Text)
}

func TestTookBackAsked(t *testing.T) {
	h := newHarness(t, ann)
	board := h.playing(t, ann, chess.White, 0)

	h.tookBack(0, protocol.Takeback{UserID: ann.ID})

	assert.Contains(t, board.status.Text, "black asks for a takeback   u: agree")
	assert.Zero(t, board.offer, "a takeback isn't a draw offer")
}

func TestTookBack(t *testing.T) {
	h := newHarness(t, ann)
	board := h.playing(t, ann, chess.White, time.Minute)
	h.moved(protocol.Move{UserID: ann.ID, Move: protocol.Ply(mv("e2", "e4"))})

	h.tookBack(0, protocol.Takeback{UserID: ann.ID, Undone: 1, Clock: &protocol.Clock{White: 40 * time.Second, Black: 30 * time.Second}})

	assert.Equal(t, chess.White, board.Turn())
	assert.Equal(t, 40*time.Second, board.clock.Left(chess.White))
	assert.Equal(t, 30*time.Second, board.clock.Left(chess.Black))

	h.tookBack(0, protocol.Takeback{UserID: bob.ID, Undone: 1})
}

func TestGameOver(t *testing.T) {
	h := newHarness(t, ann)
	board := h.playing(t, ann, chess.White, 0)

	h.gameOver(protocol.GameOver{UserID: ann.ID, Reason: "checkmate", Winner: "black"})

	assert.True(t, board.over)
	assert.Equal(t, chess.Black, board.winner)
	assert.Equal(t, "game with ann over: checkmate, black wins", h.status.Text)
	assert.Empty(t, h.games)
	assert.Empty(t, h.order)
	assert.Equal(t, "challenge", h.button(t, 0, 1).Label)
}

func TestGameOverDrawn(t *testing.T) {
	h := newHarness(t, ann)
	board := h.playing(t, ann, chess.White, 0)

	h.gameOver(protocol.GameOver{UserID: ann.ID, Reason: "draw agreed"})

	assert.True(t, board.drawn)
	assert.Equal(t, "game with ann over: draw agreed, draw", h.status.Text)
}

func TestGameOverUnknown(t *testing.T) {
	h := newHarness(t, ann)
	h.say("")

	h.gameOver(protocol.GameOver{UserID: ann.ID, Reason: "checkmate"})

	assert.Empty(t, h.status.Text)
}

func TestSetOnlineForgetsLeavers(t *testing.T) {
	h := newHarness(t, ann, bob)
	board := h.playing(t, ann, chess.White, 0)
	h.challenged(1, protocol.ChallengeResponse{UserID: bob.ID, Status: protocol.PendingChallengeStatus})

	h.setOnline(nil)

	assert.Contains(t, h.sent, bob.ID, "the server says when challenges end")
	assert.False(t, board.over, "the server says when games end")
	rendered := h.players.Render()
	assert.Contains(t, rendered, "ann (away)")
	assert.Contains(t, rendered, "bob (away)")
	assert.Contains(t, rendered, "challenged")
}

func TestResume(t *testing.T) {
	h := newHarness(t, bob)

	h.resume(protocol.RegisterResponse{Games: []protocol.Game{
		{
			Opponent: ann,
			Side:     "black",
			Limit:    5 * time.Minute,
			Moves:    []protocol.Ply{protocol.Ply(mv("e2", "e4")), protocol.Ply(mv("e7", "e5")), protocol.Ply(mv("g1", "f3"))},
			Clock:    &protocol.Clock{White: 4 * time.Minute, Black: 3 * time.Minute},
			Offer:    "white",
		},
		{Opponent: bob, Side: "white"},
		{Opponent: protocol.UserInfo{ID: uuid.New()}, Side: "nobody"},
	}})

	require.Len(t, h.games, 2)
	board := h.games[ann.ID]
	assert.Equal(t, chess.Black, board.online.side)
	assert.Equal(t, chess.Black, board.pos.Turn())
	assert.Equal(t, byte('N'), board.pos.Piece(sq("f3")))
	assert.Equal(t, 3*time.Minute, board.clock.Left(chess.Black))
	assert.Equal(t, chess.White, board.offer)
	assert.Contains(t, board.status.Text, "white asks for a draw")

	assert.Equal(t, "vs ann, 5 min   game 1 of 2", board.online.header.Text)
	assert.Contains(t, h.players.Render(), "ann (away)")
	assert.Equal(t, "you have 2 games in progress", h.status.Text)
}

func TestResumeChallenges(t *testing.T) {
	h := newHarness(t, bob)
	cat := protocol.UserInfo{ID: uuid.New(), Name: "cat"}

	h.resume(protocol.RegisterResponse{Challenges: []protocol.Challenge{
		{User: ann, Limit: 3 * time.Minute},
		{User: bob, Sent: true},
		{User: cat},
	}})

	assert.Equal(t, map[uuid.UUID]time.Duration{ann.ID: 3 * time.Minute, cat.ID: 0}, h.received)
	assert.Equal(t, map[uuid.UUID]time.Duration{bob.ID: 0}, h.sent)
	assert.Equal(t, []uuid.UUID{ann.ID, cat.ID}, h.away())
	assert.Equal(t, "you have 2 challenges to answer", h.status.Text)

	rendered := h.players.Render()
	assert.Contains(t, rendered, "ann (away)")
	assert.Contains(t, rendered, "accept")
}

func TestPlural(t *testing.T) {
	assert.Equal(t, "a game", plural(1, "game"))
	assert.Equal(t, "3 challenges", plural(3, "challenge"))
}

func TestHeaders(t *testing.T) {
	h := newHarness(t, ann, bob)
	first := h.playing(t, ann, chess.White, 3*time.Minute)
	second := h.playing(t, bob, chess.Black, 0)

	assert.Equal(t, "vs ann, 3 min   game 1 of 2", first.online.header.Text)
	assert.Equal(t, "vs bob, no timer   game 2 of 2", second.online.header.Text)
}

func TestFlip(t *testing.T) {
	h := newHarness(t, ann, bob)
	assert.Equal(t, "Close", h.flip(ann.ID, 1).String())

	h.playing(t, ann, chess.White, 0)
	assert.Equal(t, "Stay", h.flip(ann.ID, 1).String())
	assert.Equal(t, "no other games", h.status.Text)

	h.playing(t, bob, chess.White, 0)
	for _, step := range []int{1, -1, 3} {
		action := h.flip(ann.ID, step)
		require.Equal(t, "Replace", action.String())
		assert.Contains(t, screenOf(t, action).Render(), "vs bob")
	}

	h.gameOver(protocol.GameOver{UserID: ann.ID})
	action := h.flip(ann.ID, 1)
	require.Equal(t, "Replace", action.String(), "an ended game flips to the first")
	assert.Contains(t, screenOf(t, action).Render(), "vs bob")
}

func TestFlipKeys(t *testing.T) {
	h := newHarness(t, ann, bob)
	board := h.playing(t, ann, chess.White, 0)
	h.playing(t, bob, chess.White, 0)
	s := board.Screen()

	assert.Equal(t, "Replace", s.Cursor.Select(key('n')).String())
	assert.Equal(t, "Replace", s.Cursor.Select(key('p')).String())
}

func TestName(t *testing.T) {
	h := newHarness(t, ann)

	assert.Equal(t, "ann", h.name(ann.ID))
	assert.Equal(t, "that player", h.name(bob.ID))
}

func TestRequestFails(t *testing.T) {
	conn := mocks.NewMockConn(t)
	conn.EXPECT().Write(mock.Anything, mock.Anything, mock.Anything).Return(errors.New("closed"))
	l := newLobby(conn, uuid.New(), "me", "a:1", func(events.Event) {})

	l.challenge(ann.ID, 0)

	assert.Equal(t, "couldn't send", l.status.Text)
}

func TestRequestUnmarshalable(t *testing.T) {
	h := newHarness(t)

	h.request(protocol.ChallengeMessageType, make(chan int))

	assert.Equal(t, "couldn't send", h.status.Text)
	assert.Empty(t, h.writes)
}

func TestSayClears(t *testing.T) {
	defer func(d time.Duration) { statusFor = d }(statusFor)
	statusFor = time.Millisecond
	h := newHarness(t)

	h.say("hello")
	assert.Equal(t, "hello", h.status.Text)

	assert.Equal(t, "Stay", h.update(t).String())
	assert.Empty(t, h.status.Text)
}

func TestSayKeepsNewer(t *testing.T) {
	defer func(d time.Duration) { statusFor = d }(statusFor)
	statusFor = time.Millisecond
	h := newHarness(t)

	h.say("old")
	time.Sleep(10 * time.Millisecond)
	h.say("new")
	h.update(t)

	assert.Equal(t, "new", h.status.Text)
}

func TestSayNothing(t *testing.T) {
	h := newHarness(t)
	h.say("")

	assert.Empty(t, h.status.Text)
	assert.Empty(t, h.updates)
}

// serverSends has the connection hand over msgs, then hang up.
func serverSends(t *testing.T, h *harness, msgs ...any) {
	t.Helper()

	for _, m := range msgs {
		b, err := json.Marshal(m)
		require.NoError(t, err)
		h.conn.EXPECT().Reader(mock.Anything).Return(websocket.MessageText, strings.NewReader(string(b)), nil).Once()
	}
	h.conn.EXPECT().Reader(mock.Anything).Return(0, nil, errors.New("gone")).Once()
}

func envelope(t *testing.T, typ protocol.MessageType, id int, v any) protocol.Envelope {
	t.Helper()

	payload, err := json.Marshal(v)
	require.NoError(t, err)

	return protocol.Envelope{Type: typ, ID: id, Payload: payload}
}

func TestListen(t *testing.T) {
	h := newHarness(t)
	serverSends(t, h,
		envelope(t, protocol.UsersMessageType, 0, []protocol.UserInfo{ann, bob}),
		envelope(t, protocol.ChallengeMessageType, 0, protocol.ChallengeResponse{UserID: ann.ID, Status: protocol.AcceptedChallengeStatus, Side: "white"}),
		envelope(t, protocol.MoveMessageType, 0, protocol.Move{UserID: ann.ID, Move: protocol.Ply(mv("e2", "e4"))}),
		envelope(t, protocol.DrawMessageType, 0, protocol.Draw{UserID: ann.ID}),
		envelope(t, protocol.TakebackMessageType, 0, protocol.Takeback{UserID: ann.ID, Undone: 1}),
		envelope(t, protocol.GameOverMessageType, 0, protocol.GameOver{UserID: ann.ID, Reason: "white resigns", Winner: "black"}),
		envelope(t, protocol.ErrorMessageType, 4, protocol.Error{Message: "not your turn"}),
		envelope(t, "nonsense", 0, nil),
		envelope(t, protocol.MoveMessageType, 0, "not a move"),
	)

	h.listen()

	h.update(t)
	assert.Len(t, h.online, 2)

	h.update(t)
	board := h.games[ann.ID]
	require.NotNil(t, board)

	h.update(t)
	assert.Equal(t, byte('P'), board.Piece(sq("e4")))

	h.update(t)
	assert.Equal(t, "ann asks for a draw", h.status.Text)

	h.update(t)
	assert.Equal(t, chess.White, board.Turn())

	h.update(t)
	assert.True(t, board.over)

	h.update(t)
	assert.Equal(t, "not your turn", h.status.Text)

	h.update(t)
	assert.Equal(t, "connection lost", h.status.Text)

	assert.Empty(t, h.updates)
}

func TestDisconnected(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status string
	}{
		{"dropped", errors.New("EOF"), "connection lost, reconnect or forfeit"},
		{"closed", websocket.CloseError{Code: protocol.StatusInvalidMessage, Reason: "malformed message"},
			"connection lost, reconnect or forfeit"},
		{"replaced", websocket.CloseError{Code: protocol.StatusNewUserConnection, Reason: "signed in from somewhere else"},
			"signed in elsewhere"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, ann)
			board := h.playing(t, ann, chess.White, 0)

			h.disconnected(tc.err)

			assert.Contains(t, h.status.Text, tc.status)
			assert.Contains(t, board.Screen().Render(), tc.status, "shown on the game too")
			assert.Contains(t, h.screen.Render(), "disconnected")
			assert.NotContains(t, h.screen.Render(), "ann")
			assert.Equal(t, "reconnect", h.button(t, 0, 0).Label)
			assert.Equal(t, "leave", h.button(t, 1, 0).Label)

			board.online.resign()
			assert.Contains(t, h.status.Text, tc.status, "the reason stays up")
			assert.Empty(t, h.writes)
		})
	}
}

func TestReconnect(t *testing.T) {
	h := newHarness(t)
	h.disconnected(errors.New("EOF"))

	h.reconnect = func() (stgui.Action, error) { return stgui.Stay(), errors.New("couldn't reach a:1") }
	assert.Equal(t, "Stay", h.button(t, 0, 0).OnActivate().String())
	assert.Equal(t, "couldn't reach a:1", h.status.Text)

	next := stgui.NewScreen(nil)
	h.reconnect = func() (stgui.Action, error) { return stgui.Push(next), nil }
	action := h.button(t, 0, 0).OnActivate()
	assert.Equal(t, "Replace", action.String())
	assert.Same(t, next, action.Screen())
}

func TestTickRunsClocks(t *testing.T) {
	h := newHarness(t, ann)
	board := h.playing(t, ann, chess.White, time.Minute)
	done := make(chan struct{})
	defer close(done)

	go h.tick(done)
	h.update(t)

	assert.Equal(t, 59*time.Second, board.clock.Left(chess.White))
}

func TestTickStops(t *testing.T) {
	h := newHarness(t)
	done := make(chan struct{})
	stopped := make(chan struct{})

	go func() {
		h.tick(done)
		close(stopped)
	}()
	close(done)

	select {
	case <-stopped:
	case <-time.After(time.Second):
		require.FailNow(t, "tick didn't stop")
	}
}
