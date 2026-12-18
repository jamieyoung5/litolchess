package server

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jamieyoung5/litolchess/internal/chess"
	"github.com/jamieyoung5/litolchess/protocol"
)

func TestPersistRestoresGames(t *testing.T) {
	reset(t)
	path := filepath.Join(t.TempDir(), "games.log")
	saved, err := Persist(path)
	require.NoError(t, err)

	ann := newTester(t, "ann")
	bob := newTester(t, "bob")
	cat := newTester(t, "cat")
	g := startPlaying(t, ann, bob, time.Hour)
	mustPlay(t, g, ann, mv("e2", "e4"))
	mustPlay(t, g, bob, mv("e7", "e5"))
	_, err = g.draw(ann.User)
	require.NoError(t, err)
	endGame(context.Background(), startPlaying(t, ann, cat, 0), "draw agreed", 0)
	require.NoError(t, saved.Close())

	reset(t)
	saved, err = Persist(path)
	require.NoError(t, err)
	defer saved.Close()

	assert.Equal(t, 1, games.Len(), "finished games are gone")
	restored, ok := games.Get(pairOf(ann.Info.ID, bob.Info.ID))
	require.True(t, ok)
	t.Cleanup(func() { restored.finish() })

	assert.Equal(t, ann.Info, restored.white)
	assert.Equal(t, bob.Info, restored.black)
	assert.Equal(t, []chess.Move{mv("e2", "e4"), mv("e7", "e5")}, restored.moves)
	assert.Len(t, restored.history, 2)
	assert.Equal(t, chess.White, restored.pos.Turn())
	assert.Equal(t, chess.White, restored.offer)
	assert.InDelta(t, time.Hour, restored.whiteLeft, float64(time.Second))
	assert.NotNil(t, restored.timer, "the clock runs again")

	awayMu.Lock()
	assert.Contains(t, away, ann.Info.ID)
	assert.Contains(t, away, bob.Info.ID)
	awayMu.Unlock()
}

func TestPersistBadPath(t *testing.T) {
	reset(t)
	dir := t.TempDir()

	_, err := Persist(dir)

	assert.ErrorContains(t, err, "failed to load games")
}

func TestUnmarshalIllegalGame(t *testing.T) {
	var g Game
	err := json.Unmarshal([]byte(`{"Moves":[{"from_row":6,"from_col":4,"to_row":3,"to_col":4}]}`), &g)

	assert.EqualError(t, err, "move 1 is illegal")
}

func TestResume(t *testing.T) {
	ann, bob, g := match(t, time.Hour)
	mustPlay(t, g, ann, mv("e2", "e4"))
	_, err := g.draw(bob.User)
	require.NoError(t, err)

	got := g.resume(ann.Info.ID)

	assert.Equal(t, bob.Info, got.Opponent)
	assert.Equal(t, "white", got.Side)
	assert.Equal(t, time.Hour, got.Limit)
	assert.Equal(t, []protocol.Ply{protocol.Ply(mv("e2", "e4"))}, got.Moves)
	assert.Equal(t, "black", got.Offer)
	assert.Empty(t, got.Takeback)
	require.NotNil(t, got.Clock)
	assert.InDelta(t, time.Hour, got.Clock.Black, float64(time.Second))
}

func TestAbandon(t *testing.T) {
	ann, bob, g := match(t, 0)
	cat := newTester(t, "cat")
	other := startPlaying(t, cat, ann, 0)
	store.Remove(ann.Info.ID)

	abandon(ann.Info.ID)

	over := expect[protocol.GameOver](t, bob, protocol.GameOverMessageType, 0)
	assert.Equal(t, protocol.GameOver{UserID: ann.Info.ID, Reason: "opponent left", Winner: "black"}, over)

	over = expect[protocol.GameOver](t, cat, protocol.GameOverMessageType, 0)
	assert.Equal(t, protocol.GameOver{UserID: ann.Info.ID, Reason: "opponent left", Winner: "white"}, over)

	ann.quiet(t)
	assert.True(t, g.ended)
	assert.True(t, other.ended)
	assert.Zero(t, games.Len())
}

func TestAbandonBothGone(t *testing.T) {
	ann, bob, g := match(t, 0)
	store.Remove(ann.Info.ID)
	store.Remove(bob.Info.ID)

	abandon(ann.Info.ID)

	assert.True(t, g.ended)
	assert.Zero(t, games.Len())
	bob.quiet(t)
}

func TestAbandonAfterReturn(t *testing.T) {
	ann, bob, g := match(t, 0)

	abandon(ann.Info.ID)

	assert.False(t, g.ended)
	bob.quiet(t)
}

func TestGoneAndBack(t *testing.T) {
	graceFor = 20 * time.Millisecond
	t.Cleanup(func() { graceFor = 2 * time.Minute })
	ann, bob, g := match(t, 0)
	store.Remove(ann.Info.ID)

	gone(ann.Info.ID)
	back(ann.Info.ID)
	time.Sleep(4 * graceFor)
	assert.False(t, g.ended, "came back in time")

	gone(ann.Info.ID)
	over := expect[protocol.GameOver](t, bob, protocol.GameOverMessageType, 0)
	assert.Equal(t, "opponent left", over.Reason)
}
