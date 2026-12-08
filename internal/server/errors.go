package server

type ErrorType string

const (
	MalformedPayload ErrorType = "malformed_payload"
	InvalidPayload   ErrorType = "invalid_payload"
)

type Error struct {
	Type    ErrorType `json:"type"`
	Message string    `json:"message"`
}

var (
	ErrorMalformedPayload = "{\"type\":\"malformed_payload\",\"message\":\"unable to parse malformed payload\"}"
	ErrorInvalidPayload   = "{\"type\":\"invalid_payload\",\"message\":\"value in payload is invalid\"}"
)
