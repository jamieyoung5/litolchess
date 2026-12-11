// Package protocol holds the messages the client and server exchange.
package protocol

import (
	"encoding/json"
	"uuid"

	"github.com/coder/websocket"

	"github.com/jamieyoung5/littolchess/internal/chess"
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

type RegisterResponse struct {
	ID string `json:"id"`
}

type ChallengeRequest struct {
	ID uuid.UUID `json:"id"`
}

// ChallengeResponse tells a user about a challenge. UserID is the other user in
// it, and Side is the side the receiver plays once it's accepted.
type ChallengeResponse struct {
	UserID  uuid.UUID                `json:"user_id"`
	Status  ChallengeStatus          `json:"challenge_status"`
	Context ChallengeRejectedContext `json:"context,omitempty"`
	Side    string                   `json:"side,omitempty"`
}

// ChallengeSettleRequest answers the challenge between the sender and UserID.
type ChallengeSettleRequest struct {
	UserID   uuid.UUID `json:"user_id"`
	Accepted bool      `json:"accepted"`
}

// Move is a move in the game against UserID. The server sends it back to the
// player who made it and on to their opponent once it's been played.
type Move struct {
	UserID uuid.UUID  `json:"user_id"`
	Move   chess.Move `json:"move"`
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
