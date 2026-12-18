package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/jamieyoung5/gostrc/cache"

	"github.com/jamieyoung5/litolchess/internal/chess"
	"github.com/jamieyoung5/litolchess/protocol"
)

// games are the games being played, by the pair of players in them. A game
// lasts until it ends, whether or not its players are connected.
var games = cache.NewSimple[pair, *Game]()

// pair is two players, in the same order whichever way round they're given.
type pair struct {
	A, B uuid.UUID
}

func pairOf(a, b uuid.UUID) pair {
	if bytes.Compare(a[:], b[:]) > 0 {
		a, b = b, a
	}

	return pair{a, b}
}

var (
	errNotPlaying  = errors.New("not playing in this game")
	errGameOver    = errors.New("game is over")
	errNotYourTurn = errors.New("not your turn")
	errIllegalMove = errors.New("illegal move")
	errNoTakeback  = errors.New("nothing to take back")
)

// Game is one game being played on the server. Both players' connections
// and its clock use it, so everything goes through mu.
//
// A game is saved after every change, by putting it back in games while mu is
// held.
type Game struct {
	mu  sync.Mutex
	pos chess.Position
	// history is every earlier position, for takebacks, and moves are the
	// moves from the start to pos.
	history []chess.Position
	moves   []chess.Move

	white protocol.UserInfo
	black protocol.UserInfo

	// offer and takeback are the side asking for a draw or a takeback, zero
	// when nobody is.
	offer    chess.Side
	takeback chess.Side

	// limit is each side's time, zero for an untimed game. The side to move
	// has been thinking since since, which isn't yet taken off what it has left.
	limit                time.Duration
	whiteLeft, blackLeft time.Duration
	since                time.Time
	timer                *time.Timer

	ended bool
}

// turn is what came of a move.
type turn struct {
	// played is false when the mover ran out of time before it.
	played bool
	// reason is why the game ended, empty if it goes on.
	reason string
	winner chess.Side
}

func newGame(white, black protocol.UserInfo, limit time.Duration) *Game {
	g := &Game{
		pos:       chess.NewPosition(chess.Start),
		white:     white,
		black:     black,
		limit:     limit,
		whiteLeft: limit,
		blackLeft: limit,
	}

	g.mu.Lock()
	g.start()
	g.mu.Unlock()

	return g
}

// start runs the clock of the side to move from now. mu must be held.
func (g *Game) start() {
	g.since = time.Now()
	g.arm()
}

func (g *Game) key() pair {
	return pairOf(g.white.ID, g.black.ID)
}

// save records the game as it is now. mu must be held.
func (g *Game) save() {
	if !g.ended {
		games.Set(g.key(), g)
	}
}

// saved is a game as it's written to disk.
type saved struct {
	White, Black         protocol.UserInfo
	Moves                []chess.Move
	Offer, Takeback      chess.Side
	Limit                time.Duration
	WhiteLeft, BlackLeft time.Duration
}

// MarshalJSON is only called while saving, when mu is held.
func (g *Game) MarshalJSON() ([]byte, error) {
	return json.Marshal(saved{
		White:     g.white,
		Black:     g.black,
		Moves:     g.moves,
		Offer:     g.offer,
		Takeback:  g.takeback,
		Limit:     g.limit,
		WhiteLeft: g.whiteLeft,
		BlackLeft: g.blackLeft,
	})
}

// UnmarshalJSON replays a saved game. Its clock doesn't run until start.
func (g *Game) UnmarshalJSON(data []byte) error {
	var s saved
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}

	g.pos = chess.NewPosition(chess.Start)
	for i, m := range s.Moves {
		if !g.pos.Legal(m) {
			return fmt.Errorf("move %d is illegal", i+1)
		}
		g.history = append(g.history, g.pos.Clone())
		g.pos.Apply(m)
	}

	g.moves = s.Moves
	g.white, g.black = s.White, s.Black
	g.offer, g.takeback = s.Offer, s.Takeback
	g.limit, g.whiteLeft, g.blackLeft = s.Limit, s.WhiteLeft, s.BlackLeft

	return nil
}

// play makes u's move.
func (g *Game) play(u *User, m chess.Move) (turn, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	side, err := g.playing(u)
	if err != nil {
		return turn{}, err
	}

	if g.pos.Turn() != side {
		return turn{}, errNotYourTurn
	}

	if !g.pos.Legal(m) {
		return turn{}, errIllegalMove
	}

	if !g.spend(side) {
		return turn{reason: side.String() + " ran out of time", winner: side.Other()}, nil
	}

	g.history = append(g.history, g.pos.Clone())
	g.moves = append(g.moves, m)
	g.pos.Apply(m)

	// Moving is how the side that was asked turns a draw down.
	if g.offer == g.pos.Turn() {
		g.offer = 0
	}
	g.takeback = 0

	reason, winner := g.pos.Outcome()
	if reason == "" {
		g.arm()
	}
	g.save()

	return turn{played: true, reason: reason, winner: winner}, nil
}

// draw offers a draw for u, and reports whether it was already on offer from
// the other side, which makes it agreed.
func (g *Game) draw(u *User) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	side, err := g.playing(u)
	if err != nil {
		return false, err
	}

	if g.offer == side.Other() {
		return true, nil
	}

	g.offer = side
	g.save()
	return false, nil
}

// takeBack asks for a takeback for u, or agrees to the other side's. Once
// agreed it returns how many moves were taken back.
func (g *Game) takeBack(u *User) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	side, err := g.playing(u)
	if err != nil {
		return 0, err
	}

	if g.takeback != side.Other() {
		if g.undoes(side) == 0 {
			return 0, errNoTakeback
		}

		g.takeback = side
		g.save()
		return 0, nil
	}

	n := g.undoes(side.Other())
	g.takeback = 0
	if n == 0 {
		return 0, errNoTakeback
	}

	// Time already spent stays spent.
	g.spend(g.pos.Turn())

	g.pos = g.history[len(g.history)-n]
	g.history = g.history[:len(g.history)-n]
	g.moves = g.moves[:len(g.moves)-n]
	g.offer = 0
	g.arm()
	g.save()

	return n, nil
}

// undoes is how many moves to take back so that side's last move is undone,
// zero if it has none.
func (g *Game) undoes(side chess.Side) int {
	n := 1
	if g.pos.Turn() == side {
		n = 2
	}

	if len(g.history) < n {
		return 0
	}

	return n
}

// playing is the side u plays, if the game is still going.
func (g *Game) playing(u *User) (chess.Side, error) {
	side, ok := g.side(u)
	if !ok {
		return 0, errNotPlaying
	}

	if reason, _ := g.pos.Outcome(); g.ended || reason != "" {
		return 0, errGameOver
	}

	return side, nil
}

// spend takes the time side has been thinking off its clock and starts the
// next stretch from now. It reports false if that ran the clock out.
func (g *Game) spend(side chess.Side) bool {
	now := time.Now()
	used := now.Sub(g.since)
	g.since = now

	if g.limit == 0 {
		return true
	}

	left := &g.whiteLeft
	if side == chess.Black {
		left = &g.blackLeft
	}

	*left = max(*left-used, 0)
	return *left > 0
}

// arm sets the clock to end the game when the side to move runs out.
func (g *Game) arm() {
	if g.limit == 0 {
		return
	}

	if g.timer != nil {
		g.timer.Stop()
	}

	left := g.whiteLeft
	if g.pos.Turn() == chess.Black {
		left = g.blackLeft
	}

	g.timer = time.AfterFunc(left-time.Since(g.since), g.flag)
}

// flag ends the game if the side to move is out of time.
func (g *Game) flag() {
	g.mu.Lock()
	if g.ended {
		g.mu.Unlock()
		return
	}

	side := g.pos.Turn()
	if g.spend(side) {
		// woke a little early
		g.arm()
		g.mu.Unlock()
		return
	}
	g.mu.Unlock()

	endGame(context.Background(), g, side.String()+" ran out of time", side.Other())
}

// finish stops the game for good and forgets it. It reports false if the game
// had already finished.
func (g *Game) finish() bool {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.ended {
		return false
	}

	g.ended = true
	if g.timer != nil {
		g.timer.Stop()
	}
	games.RemoveIf(g.key(), func(other *Game) bool { return other == g })

	return true
}

// clock is the time each side has left, nil for an untimed game.
func (g *Game) clock() *protocol.Clock {
	if g.limit == 0 {
		return nil
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	return &protocol.Clock{White: g.whiteLeft, Black: g.blackLeft}
}

// opponent is whoever the player with id is playing.
func (g *Game) opponent(id uuid.UUID) protocol.UserInfo {
	if id == g.white.ID {
		return g.black
	}

	return g.white
}

// side is the side u plays.
func (g *Game) side(u *User) (chess.Side, bool) {
	return g.sideOf(u.Info.ID)
}

func (g *Game) sideOf(id uuid.UUID) (chess.Side, bool) {
	switch id {
	case g.white.ID:
		return chess.White, true
	case g.black.ID:
		return chess.Black, true
	}

	return 0, false
}

// resume is what the player with id needs to carry on with the game.
func (g *Game) resume(id uuid.UUID) protocol.Game {
	g.mu.Lock()
	defer g.mu.Unlock()

	side, _ := g.sideOf(id)
	resp := protocol.Game{
		Opponent: g.opponent(id),
		Side:     side.String(),
		Limit:    g.limit,
		Moves:    make([]protocol.Ply, len(g.moves)),
	}
	for i, m := range g.moves {
		resp.Moves[i] = protocol.Ply(m)
	}

	if g.limit > 0 {
		clock := protocol.Clock{White: g.whiteLeft, Black: g.blackLeft}
		left := &clock.White
		if g.pos.Turn() == chess.Black {
			left = &clock.Black
		}
		*left = max(*left-time.Since(g.since), 0)
		resp.Clock = &clock
	}

	if g.offer != 0 {
		resp.Offer = g.offer.String()
	}
	if g.takeback != 0 {
		resp.Takeback = g.takeback.String()
	}

	return resp
}

// gamesOf are the games the player with id is in, by opponent's name.
func gamesOf(id uuid.UUID) []*Game {
	var theirs []*Game
	for _, g := range games.Values() {
		if _, ok := g.sideOf(id); ok {
			theirs = append(theirs, g)
		}
	}

	slices.SortFunc(theirs, func(a, b *Game) int {
		return cmp.Compare(a.opponent(id).Name, b.opponent(id).Name)
	})

	return theirs
}

func (u *User) move(ctx context.Context, msg protocol.Envelope) bool {
	var req protocol.Move
	game, done, ok := u.game(ctx, msg, &req, &req.UserID)
	if !ok {
		return done
	}

	t, err := game.play(u, chess.Move(req.Move))
	if err != nil {
		return u.refuse(ctx, msg.ID, protocol.InvalidPayload, err.Error())
	}

	opponent := game.opponent(u.Info.ID)
	if t.played {
		clock := game.clock()
		tellPlayer(ctx, opponent.ID, protocol.MoveMessageType, protocol.Move{UserID: u.Info.ID, Move: req.Move, Clock: clock})

		if done := u.reply(ctx, protocol.MoveMessageType, msg.ID, protocol.Move{UserID: opponent.ID, Move: req.Move, Clock: clock}); done {
			return true
		}
	}

	if t.reason != "" {
		endGame(ctx, game, t.reason, t.winner)
	}

	return false
}

func (u *User) resign(ctx context.Context, msg protocol.Envelope) bool {
	var req protocol.Resign
	game, done, ok := u.game(ctx, msg, &req, &req.UserID)
	if !ok {
		return done
	}

	side, _ := game.side(u)
	endGame(ctx, game, side.String()+" resigns", side.Other())

	return false
}

func (u *User) draw(ctx context.Context, msg protocol.Envelope) bool {
	var req protocol.Draw
	game, done, ok := u.game(ctx, msg, &req, &req.UserID)
	if !ok {
		return done
	}

	agreed, err := game.draw(u)
	if err != nil {
		return u.refuse(ctx, msg.ID, protocol.InvalidPayload, err.Error())
	}

	if agreed {
		endGame(ctx, game, "draw agreed", 0)
		return false
	}

	opponent := game.opponent(u.Info.ID)
	tellPlayer(ctx, opponent.ID, protocol.DrawMessageType, protocol.Draw{UserID: u.Info.ID})
	return u.reply(ctx, protocol.DrawMessageType, msg.ID, protocol.Draw{UserID: opponent.ID})
}

func (u *User) takeback(ctx context.Context, msg protocol.Envelope) bool {
	var req protocol.Takeback
	game, done, ok := u.game(ctx, msg, &req, &req.UserID)
	if !ok {
		return done
	}

	undone, err := game.takeBack(u)
	if err != nil {
		return u.refuse(ctx, msg.ID, protocol.InvalidPayload, err.Error())
	}

	opponent := game.opponent(u.Info.ID)
	clock := game.clock()
	tellPlayer(ctx, opponent.ID, protocol.TakebackMessageType, protocol.Takeback{UserID: u.Info.ID, Undone: undone, Clock: clock})

	return u.reply(ctx, protocol.TakebackMessageType, msg.ID, protocol.Takeback{UserID: opponent.ID, Undone: undone, Clock: clock})
}

// game reads msg's payload into req and finds u's game against the user it
// names. If either fails it replies with why, and done is whether that ended
// the connection.
func (u *User) game(ctx context.Context, msg protocol.Envelope, req any, with *uuid.UUID) (game *Game, done, ok bool) {
	if err := json.Unmarshal(msg.Payload, req); err != nil {
		return nil, u.refuse(ctx, msg.ID, protocol.MalformedPayload, err.Error()), false
	}

	game, ok = games.Get(pairOf(u.Info.ID, *with))
	if !ok {
		return nil, u.refuse(ctx, msg.ID, protocol.InvalidPayload, "no game with that user"), false
	}

	return game, false, true
}

// refuse replies with an error and reports whether the connection is done.
func (u *User) refuse(ctx context.Context, id int, t protocol.ErrorType, message string) bool {
	return u.reply(ctx, protocol.ErrorMessageType, id, protocol.Error{Type: t, Message: message})
}

// tellPlayer tells the player with id something, if they're connected.
func tellPlayer(ctx context.Context, id uuid.UUID, t protocol.MessageType, v any) {
	if u, ok := store.Get(id); ok {
		_ = u.tell(ctx, t, v)
	}
}

// endGame finishes the game and tells both players how it ended. A game only
// ends once.
func endGame(ctx context.Context, g *Game, reason string, winner chess.Side) {
	if !g.finish() {
		return
	}

	over := protocol.GameOver{Reason: reason}
	if winner != 0 {
		over.Winner = winner.String()
	}

	over.UserID = g.black.ID
	tellPlayer(ctx, g.white.ID, protocol.GameOverMessageType, over)

	over.UserID = g.white.ID
	tellPlayer(ctx, g.black.ID, protocol.GameOverMessageType, over)
}
