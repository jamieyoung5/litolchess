package protocol_test

import (
	"encoding/json"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jamieyoung5/littolchess/internal/chess"
	"github.com/jamieyoung5/littolchess/internal/protocol"
)

func TestMoveRoundTrip(t *testing.T) {
	want := protocol.Move{
		UserID: uuid.New(),
		Move:   chess.Move{FromRow: 6, FromCol: 4, ToRow: 4, ToCol: 4, Promote: 'N'},
		Clock:  &protocol.Clock{White: time.Minute, Black: 2 * time.Minute},
	}

	b, err := json.Marshal(want)
	require.NoError(t, err)

	var got protocol.Move
	require.NoError(t, json.Unmarshal(b, &got))
	assert.Equal(t, want, got)
}

func TestOptionalFieldsLeftOut(t *testing.T) {
	for _, v := range []any{
		protocol.Move{},
		protocol.Takeback{},
		protocol.ChallengeRequest{},
		protocol.ChallengeResponse{},
		protocol.GameOver{},
	} {
		b, err := json.Marshal(v)
		require.NoError(t, err)

		for _, field := range []string{"clock", "undone", "limit", "context", "side", "winner"} {
			assert.NotContains(t, string(b), `"`+field+`"`, "%T", v)
		}
	}
}
