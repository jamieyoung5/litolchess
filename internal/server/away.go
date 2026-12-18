package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
	"uuid"

	"github.com/jamieyoung5/gostrc/persist"
)

// graceFor is how long a player can be gone before they forfeit their games.
var graceFor = 2 * time.Minute

var (
	awayMu sync.Mutex
	// away are the timers of players who have gone, by id.
	away = make(map[uuid.UUID]*time.Timer)
)

// Persist loads the games and challenges saved in dir and saves every change
// to them from then on. Closing it saves the last changes.
//
// Every player starts out gone, so a player who doesn't come back within
// graceFor forfeits their games and loses their challenges.
func Persist(dir string) (io.Closer, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("failed to create data directory: %v", err)
	}

	gamesLog, err := persist.Open(filepath.Join(dir, "games.log"), games, persist.WithPerm(0o600))
	if err != nil {
		return nil, fmt.Errorf("failed to load games: %v", err)
	}

	challengesLog, err := persist.Open(filepath.Join(dir, "challenges.log"), challenges, persist.WithPerm(0o600))
	if err != nil {
		_ = gamesLog.Close()
		return nil, fmt.Errorf("failed to load challenges: %v", err)
	}

	for players, g := range games.All() {
		g.mu.Lock()
		g.start()
		g.mu.Unlock()

		gone(players.From)
		gone(players.To)
	}
	for players := range challenges.All() {
		gone(players.From)
		gone(players.To)
	}

	return logs{gamesLog, challengesLog}, nil
}

type logs []io.Closer

func (ls logs) Close() error {
	var errs []error
	for _, l := range ls {
		errs = append(errs, l.Close())
	}

	return errors.Join(errs...)
}

// gone gives the player with id graceFor to come back to their games and
// challenges.
func gone(id uuid.UUID) {
	awayMu.Lock()
	defer awayMu.Unlock()

	if t, ok := away[id]; ok {
		t.Stop()
	}
	away[id] = time.AfterFunc(graceFor, func() { abandon(id) })
}

// isAway reports whether the player with id has gone but still has time to
// come back.
func isAway(id uuid.UUID) bool {
	awayMu.Lock()
	defer awayMu.Unlock()

	_, ok := away[id]
	return ok
}

// back stops the player with id forfeiting.
func back(id uuid.UUID) {
	awayMu.Lock()
	defer awayMu.Unlock()

	if t, ok := away[id]; ok {
		t.Stop()
		delete(away, id)
	}
}

// abandon ends the games and challenges of a player who didn't come back.
// Their opponents win, unless they're gone too, when the game is dropped.
func abandon(id uuid.UUID) {
	back(id)
	if _, ok := store.Get(id); ok {
		return
	}

	for _, g := range gamesOf(id) {
		stayed := g.opponent(id).ID
		if _, ok := store.Get(stayed); !ok {
			g.finish()
			continue
		}

		side, _ := g.sideOf(stayed)
		endGame(context.Background(), g, "opponent left", side)
	}

	dropChallenges(id)
}
