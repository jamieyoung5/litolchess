// Package protocol holds the messages the client and server exchange.
package protocol

import (
	"encoding/json"
	"time"
	"uuid"

	"github.com/coder/websocket"
)

type MessageType string

const (
	RegisterMessageType        MessageType = "register"
	DeregisterMessageType      MessageType = "deregister"
	ChallengeMessageType       MessageType = "challenge"
	ChallengeSettleMessageType MessageType = "challengeSettle"
	MoveMessageType            MessageType = "move"
	ResignMessageType          MessageType = "resign"
	GameOverMessageType        MessageType = "game_over"
	DrawMessageType            MessageType = "draw"
	TakebackMessageType        MessageType = "takeback"
	UsersMessageType           MessageType = "users"
	ErrorMessageType           MessageType = "error"
)

type ChallengeStatus string

const (
	AcceptedChallengeStatus ChallengeStatus = "accepted"
	RejectedChallengeStatus ChallengeStatus = "rejected"
	PendingChallengeStatus  ChallengeStatus = "pending"
)

type ChallengeRejectedContext string

const (
	RejectedInternalError ChallengeRejectedContext = "internal_error"
	RejectedUser          ChallengeRejectedContext = "user"
	RejectedUnavailable   ChallengeRejectedContext = "unavailable"
)

// Close codes the server uses on top of the standard websocket ones.
const (
	StatusRegistrationTimeout websocket.StatusCode = 4001
	StatusInvalidRegistration websocket.StatusCode = 4002
	StatusResponseTimeout     websocket.StatusCode = 4003
	StatusInvalidMessage      websocket.StatusCode = 4004
	StatusNewUserConnection   websocket.StatusCode = 4005
)

// Envelope wraps every message. What Payload holds depends on Type.
type Envelope struct {
	Type    MessageType     `json:"type"`
	ID      int             `json:"id"`
	Payload json.RawMessage `json:"payload"`
}

type RegisterRequest struct {
	Name          string `json:"name"`
	ClientVersion string `json:"client_version"`
}

// RegisterResponse welcomes a user. Games and Challenges are the games
// they're still in and the challenges still waiting on them or someone else.
type RegisterResponse struct {
	ID         string      `json:"id"`
	Games      []Game      `json:"games,omitempty"`
	Challenges []Challenge `json:"challenges,omitempty"`
}

// Challenge is a challenge waiting for an answer, between the user and User.
// Sent is whether the user made it.
type Challenge struct {
	User  UserInfo      `json:"user"`
	Sent  bool          `json:"sent,omitempty"`
	Limit time.Duration `json:"limit,omitempty"`
}

// Game is a game in progress against Opponent, played as Side. Moves are the
// moves so far, and Offer and Takeback are the side asking for a draw or a
// takeback, if one is.
type Game struct {
	Opponent UserInfo      `json:"opponent"`
	Side     string        `json:"side"`
	Limit    time.Duration `json:"limit,omitempty"`
	Moves    []Ply         `json:"moves,omitempty"`
	Clock    *Clock        `json:"clock,omitempty"`
	Offer    string        `json:"offer,omitempty"`
	Takeback string        `json:"takeback,omitempty"`
}

// ChallengeRequest challenges ID to a game with Limit on each clock, zero for
// an untimed game.
type ChallengeRequest struct {
	ID    uuid.UUID     `json:"id"`
	Limit time.Duration `json:"limit,omitempty"`
}

// ChallengeResponse tells a user about a challenge. UserID is the other user in
// it, and Side is the side the receiver plays once it's accepted.
type ChallengeResponse struct {
	UserID  uuid.UUID                `json:"user_id"`
	Status  ChallengeStatus          `json:"challenge_status"`
	Context ChallengeRejectedContext `json:"context,omitempty"`
	Side    string                   `json:"side,omitempty"`
	Limit   time.Duration            `json:"limit,omitempty"`
}

// ChallengeSettleRequest answers the challenge between the sender and UserID.
type ChallengeSettleRequest struct {
	UserID   uuid.UUID `json:"user_id"`
	Accepted bool      `json:"accepted"`
}

// Move is a move in the game against UserID. The server sends it back to the
// player who made it and on to their opponent once it's been played.
type Move struct {
	UserID uuid.UUID `json:"user_id"`
	Move   Ply       `json:"move"`
	Clock  *Clock    `json:"clock,omitempty"`
}

// Ply is one side moving a piece from one square to another. Rows count down
// from black's back rank, so row 0 is rank 8 and row 7 is rank 1, and columns
// count from file a at 0 to file h at 7. Its fields match chess.Move's, so the
// two convert directly.
type Ply struct {
	FromRow int `json:"from_row"`
	FromCol int `json:"from_col"`
	ToRow   int `json:"to_row"`
	ToCol   int `json:"to_col"`

	// Promote is what a pawn reaching the far rank becomes, as an uppercase
	// letter: 'Q', 'R', 'B' or 'N'. Zero means a queen.
	Promote byte `json:"promote,omitempty"`
}

// Clock is the time each side has left, as the server counts it.
type Clock struct {
	White time.Duration `json:"white"`
	Black time.Duration `json:"black"`
}

// Draw offers a draw in the game against UserID, or accepts theirs.
type Draw struct {
	UserID uuid.UUID `json:"user_id"`
}

// Takeback asks to take back a move in the game against UserID, or agrees to
// theirs. Once agreed, the server sends Undone: how many moves to take back.
type Takeback struct {
	UserID uuid.UUID `json:"user_id"`
	Undone int       `json:"undone,omitempty"`
	Clock  *Clock    `json:"clock,omitempty"`
}

// Resign gives up the game against UserID.
type Resign struct {
	UserID uuid.UUID `json:"user_id"`
}

// GameOver ends the game against UserID. Winner is the side that won, empty
// for a draw.
type GameOver struct {
	UserID uuid.UUID `json:"user_id"`
	Reason string    `json:"reason"`
	Winner string    `json:"winner,omitempty"`
}

// UserInfo is what other users get to see of a user. DisplayID is a short
// tag for telling apart users with the same name.
type UserInfo struct {
	ID        uuid.UUID `json:"id"`
	DisplayID string    `json:"display_id"`
	Name      string    `json:"name"`
}

type ErrorType string

const (
	MalformedPayload ErrorType = "malformed_payload"
	InvalidPayload   ErrorType = "invalid_payload"
)

type Error struct {
	Type    ErrorType `json:"type"`
	Message string    `json:"message"`
}
