package server

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"time"
	"uuid"

	"github.com/jamieyoung5/gostrc/cache"
	"go.uber.org/zap"

	"github.com/jamieyoung5/littolchess/internal/protocol"
)

const sendTimeout = 5 * time.Second

var store = cache.NewSimple[uuid.UUID, *User]()

type Client struct {
	Version string
}

// User is one connected client.
type User struct {
	Info   protocol.UserInfo
	Client *Client
	conn   protocol.Conn
	queue  chan<- any
	log    *zap.Logger

	// done is closed once the user's connection has been cleaned up.
	done chan struct{}
}

func newUser(c protocol.Conn, queue chan<- any, log *zap.Logger, id uuid.UUID) *User {
	return &User{
		Info:  protocol.UserInfo{ID: id},
		conn:  c,
		queue: queue,
		log:   log,
		done:  make(chan struct{}),
	}
}

// send queues v to be written to the user, giving up after sendTimeout.
func (u *User) send(ctx context.Context, v any) error {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()

	select {
	case u.queue <- v:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// reply sends v to the user and reports whether the connection is done.
func (u *User) reply(ctx context.Context, t protocol.MessageType, id int, v any) bool {
	msg, err := envelope(t, id, v)
	if err == nil {
		err = u.send(ctx, msg)
	}
	if err != nil {
		_ = u.conn.Close(protocol.StatusResponseTimeout, err.Error())
		return true
	}

	return false
}

func envelope(t protocol.MessageType, id int, v any) (protocol.Envelope, error) {
	payload, err := json.Marshal(v)
	if err != nil {
		return protocol.Envelope{}, err
	}

	return protocol.Envelope{Type: t, ID: id, Payload: payload}, nil
}

// broadcastUsers tells every registered user who is online.
func broadcastUsers() {
	users := store.Values()

	payload, err := json.Marshal(online(users))
	if err != nil {
		return
	}

	msg := protocol.Envelope{Type: protocol.UsersMessageType, Payload: payload}
	for _, u := range users {
		select {
		case u.queue <- msg:
		default:
			// queue is full, they'll get the next one
		}
	}
}

// online returns the info of users, sorted by name.
func online(users []*User) []protocol.UserInfo {
	infos := make([]protocol.UserInfo, len(users))
	for i, u := range users {
		infos[i] = u.Info
	}
	slices.SortFunc(infos, func(a, b protocol.UserInfo) int {
		return cmp.Compare(a.Name, b.Name)
	})

	return infos
}
