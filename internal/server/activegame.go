package server

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"uuid"

	"github.com/jamieyoung5/gostrc"

	"github.com/jamieyoung5/littolchess/internal/chess"
	"github.com/jamieyoung5/littolchess/internal/protocol"
)

var games = gostrc.NewGraph[uuid.UUID, *Game]()

var (
	errNotPlaying  = errors.New("not playing in this game")
	errGameOver    = errors.New("game is over")
	errNotYourTurn = errors.New("not your turn")
	errIllegalMove = errors.New("illegal move")
)

// Game is one game being played on the server. Both players' connections
// use it, so everything goes through mu.
type Game struct {
	mu  sync.Mutex
	pos chess.Position

	white *User
	black *User
}

func newGame(white, black *User) *Game {
	return &Game{
		pos:   chess.NewPosition(chess.Start),
		white: white,
		black: black,
	}
}

// play makes u's move and returns why the game ended, or empty if it goes on,
// and who won.
func (g *Game) play(u *User, m chess.Move) (string, chess.Side, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	side, ok := g.side(u)
	if !ok {
		return "", 0, errNotPlaying
	}

	if reason, _ := g.pos.Outcome(); reason != "" {
		return "", 0, errGameOver
	}

	if g.pos.Turn() != side {
		return "", 0, errNotYourTurn
	}

	if !g.pos.Legal(m) {
		return "", 0, errIllegalMove
	}

	g.pos.Apply(m)

	reason, winner := g.pos.Outcome()
	return reason, winner, nil
}

// opponent is whoever u is playing.
func (g *Game) opponent(u *User) *User {
	if u == g.white {
		return g.black
	}

	return g.white
}

// side is the side u plays.
func (g *Game) side(u *User) (chess.Side, bool) {
	switch u {
	case g.white:
		return chess.White, true
	case g.black:
		return chess.Black, true
	}

	return 0, false
}

func (u *User) move(ctx context.Context, msg protocol.Envelope) bool {
	var req protocol.Move
	if err := json.Unmarshal(msg.Payload, &req); err != nil {
		return u.reply(ctx, protocol.ErrorMessageType, msg.ID, protocol.Error{
			Type:    protocol.MalformedPayload,
			Message: err.Error(),
		})
	}

	game, ok := games.Edge(u.Info.ID, req.UserID)
	if !ok {
		return u.reply(ctx, protocol.ErrorMessageType, msg.ID, protocol.Error{
			Type:    protocol.InvalidPayload,
			Message: "no game with that user",
		})
	}

	reason, winner, err := game.play(u, req.Move)
	if err != nil {
		return u.reply(ctx, protocol.ErrorMessageType, msg.ID, protocol.Error{
			Type:    protocol.InvalidPayload,
			Message: err.Error(),
		})
	}

	opponent := game.opponent(u)
	_ = opponent.tell(ctx, protocol.MoveMessageType, protocol.Move{UserID: u.Info.ID, Move: req.Move})

	if done := u.reply(ctx, protocol.MoveMessageType, msg.ID, protocol.Move{UserID: opponent.Info.ID, Move: req.Move}); done {
		return true
	}

	if reason != "" {
		endGame(ctx, u, opponent, reason, winner)
	}

	return false
}

func (u *User) resign(ctx context.Context, msg protocol.Envelope) bool {
	var req protocol.Resign
	if err := json.Unmarshal(msg.Payload, &req); err != nil {
		return u.reply(ctx, protocol.ErrorMessageType, msg.ID, protocol.Error{
			Type:    protocol.MalformedPayload,
			Message: err.Error(),
		})
	}

	game, ok := games.Edge(u.Info.ID, req.UserID)
	if !ok {
		return u.reply(ctx, protocol.ErrorMessageType, msg.ID, protocol.Error{
			Type:    protocol.InvalidPayload,
			Message: "no game with that user",
		})
	}

	side, _ := game.side(u)
	endGame(ctx, u, game.opponent(u), side.String()+" resigns", side.Other())

	return false
}

// endGame removes the game between a and b and tells them both how it ended.
// Removing it claims it, so a game only ends once.
func endGame(ctx context.Context, a, b *User, reason string, winner chess.Side) {
	if _, ok := games.RemoveEdge(a.Info.ID, b.Info.ID); !ok {
		return
	}

	over := protocol.GameOver{Reason: reason}
	if winner != 0 {
		over.Winner = winner.String()
	}

	over.UserID = b.Info.ID
	_ = a.tell(ctx, protocol.GameOverMessageType, over)

	over.UserID = a.Info.ID
	_ = b.tell(ctx, protocol.GameOverMessageType, over)
}

// dropGames ends every game the user is in, giving each to their opponent.
func dropGames(id uuid.UUID) {
	for _, game := range games.RemoveNode(id) {
		var left, stayed *User
		if game.white.Info.ID == id {
			left, stayed = game.white, game.black
		} else {
			left, stayed = game.black, game.white
		}

		side, _ := game.side(stayed)
		msg, err := envelope(protocol.GameOverMessageType, 0, protocol.GameOver{
			UserID: left.Info.ID,
			Reason: "opponent left",
			Winner: side.String(),
		})
		if err != nil {
			continue
		}

		select {
		case stayed.queue <- msg:
		default:
			// queue is full, drop the notice
		}
	}
}
