package server

import (
	"cmp"
	"encoding/json"
	"slices"
	"uuid"

	"github.com/coder/websocket"
	"github.com/jamieyoung5/gostrc/cache"
)

type Client struct {
	Version string
}

type User struct {
	Id     uuid.UUID
	Name   string
	Client *Client
	conn   *websocket.Conn
	send   chan<- any
}

var store *cache.Simple[uuid.UUID, *User] = cache.NewSimple[uuid.UUID, *User]()

// UserInfo is what other users get to see of a user. DisplayID is a short
// tag for telling apart users with the same name.
type UserInfo struct {
	ID        string `json:"id"`
	DisplayID string `json:"display_id"`
	Name      string `json:"name"`
}

// broadcastUsers tells every registered user who is online.
func broadcastUsers() {
	users := store.Values()

	online := make([]UserInfo, len(users))
	for i, u := range users {
		id := u.Id.String()
		online[i] = UserInfo{ID: id, DisplayID: id[:4], Name: u.Name}
	}
	slices.SortFunc(online, func(a, b UserInfo) int {
		return cmp.Compare(a.Name, b.Name)
	})

	payload, err := json.Marshal(online)
	if err != nil {
		return
	}

	msg := Envelope{Type: UsersMessageType, Payload: payload}
	for _, u := range users {
		select {
		case u.send <- msg:
		default:
			// queue is full, they'll get the next one
		}
	}
}
