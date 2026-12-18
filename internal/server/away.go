package server

import (
	"context"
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

// Persist loads the games saved at path and saves every change to them from
// then on. Closing it saves the last changes.
//
// Every player starts out gone, so a player who doesn't come back within
// graceFor forfeits.
func Persist(path string) (io.Closer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("failed to create data directory: %v", err)
	}

	log, err := persist.Open(path, games, persist.WithPerm(0o600))
	if err != nil {
		return nil, fmt.Errorf("failed to load games: %v", err)
	}

	for _, g := range games.Values() {
		g.mu.Lock()
		g.start()
		g.mu.Unlock()

		gone(g.white.ID)
		gone(g.black.ID)
	}

	return log, nil
}

// gone gives the player with id graceFor to come back to their games.
func gone(id uuid.UUID) {
	awayMu.Lock()
	defer awayMu.Unlock()

	if t, ok := away[id]; ok {
		t.Stop()
	}
	away[id] = time.AfterFunc(graceFor, func() { abandon(id) })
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

// abandon ends the games of a player who didn't come back. Their opponents
// win, unless they're gone too, when the game is dropped.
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
}
