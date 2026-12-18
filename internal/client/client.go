package client

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"time"
	"uuid"

	"github.com/coder/websocket"
	"github.com/jamieyoung5/gostrc/cache"
	"github.com/jamieyoung5/stgui"
	"github.com/jamieyoung5/stgui/events"

	"github.com/jamieyoung5/litolchess/protocol"
)

// version is sent when registering. The server allows up to 6 characters.
const version = "0.1"

// joinTimeout covers dialling and registering.
const joinTimeout = 5 * time.Second

// knownHosts is a kv store pinning host addresses against x509 fingerprints.
var knownHosts = cache.NewSimple[string, string]()

// update is a change to the screen from the connection. It runs on the event
// loop, where widgets are safe to touch, and says where the app goes next.
type update struct {
	events.Msg
	apply func() stgui.Action
}

// quietly is an update that leaves the app where it is.
func quietly(apply func()) update {
	return update{apply: func() stgui.Action {
		apply()
		return stgui.Stay()
	}}
}

// join connects to the server at addr and registers as name. Server messages
// come back through send.
func join(addr, name string, send func(events.Event)) (stgui.Action, error) {
	cert, err := identity()
	if err != nil {
		return stgui.Stay(), err
	}

	if err := loadKnownHosts(); err != nil {
		return stgui.Stay(), err
	}

	ctx, cancel := context.WithTimeout(context.Background(), joinTimeout)
	defer cancel()

	c, err := dial(ctx, addr, cert)
	if errors.Is(err, errHostChanged) {
		return stgui.Stay(), fmt.Errorf("%s's key has changed since you last joined", addr)
	}
	if err != nil {
		return stgui.Stay(), fmt.Errorf("couldn't reach %s", addr)
	}

	id, welcome, err := register(ctx, c, name)
	if err != nil {
		c.CloseNow()
		return stgui.Stay(), err
	}

	l := newLobby(c, id, name, send)
	l.resume(welcome)
	go l.listen()

	return stgui.Push(l.screen), nil
}

// errHostChanged is a server showing a different key from the one pinned for it.
var errHostChanged = errors.New("host key changed")

// dial connects to addr over TLS, presenting cert if the server asks. The
// server's key is trusted the first time and pinned, and must match the pin
// after that.
func dial(ctx context.Context, addr string, cert tls.Certificate) (*websocket.Conn, error) {
	var seen string

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{
		Certificates: []tls.Certificate{cert},
		// The pin stands in for the usual chain checks.
		InsecureSkipVerify: true,
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("server sent no certificate")
			}

			seen = protocol.Fingerprint(cs.PeerCertificates[0])
			if pinned, ok := knownHosts.Get(addr); ok && pinned != seen {
				return errHostChanged
			}

			return nil
		},
	}

	c, _, err := websocket.Dial(ctx, "wss://"+addr+"/ws", &websocket.DialOptions{
		HTTPClient: &http.Client{Transport: transport},
	})
	if err != nil {
		return nil, err
	}

	// Pinned only once the handshake has proven the server holds the key.
	if _, ok := knownHosts.Get(addr); !ok {
		if err := storeKnownHost(addr, seen); err != nil {
			c.CloseNow()
			return nil, err
		}
	}

	return c, nil
}

// register signs in as name and returns the id the server gave us, and its
// welcome.
func register(ctx context.Context, c protocol.Conn, name string) (uuid.UUID, protocol.RegisterResponse, error) {
	payload, err := json.Marshal(protocol.RegisterRequest{Name: name, ClientVersion: version})
	if err != nil {
		return uuid.Nil(), protocol.RegisterResponse{}, err
	}

	err = protocol.Write(ctx, c, protocol.Envelope{Type: protocol.RegisterMessageType, Payload: payload})
	if err != nil {
		return uuid.Nil(), protocol.RegisterResponse{}, errors.New("couldn't register")
	}

	var resp protocol.RegisterResponse
	if err := protocol.Read(ctx, c, &resp); err != nil {
		var closed websocket.CloseError
		if errors.As(err, &closed) {
			return uuid.Nil(), protocol.RegisterResponse{}, fmt.Errorf("refused: %s", closed.Reason)
		}
		return uuid.Nil(), protocol.RegisterResponse{}, errors.New("no reply from server")
	}

	id, err := uuid.Parse(resp.ID)
	if err != nil {
		return uuid.Nil(), protocol.RegisterResponse{}, errors.New("bad reply from server")
	}

	return id, resp, nil
}

// leave deregisters and closes the connection.
func leave(c protocol.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	_ = protocol.Write(ctx, c, protocol.Envelope{Type: protocol.DeregisterMessageType})
	_ = c.Close(websocket.StatusNormalClosure, "")
}

// clientConfigPath is where the client keeps its identity and known hosts.
func clientConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("failed to locate config directory: %v", err)
	}

	return filepath.Join(dir, "litolchess"), nil
}

// knownHostsPath is where pinned hosts are kept.
func knownHostsPath() (string, error) {
	configPath, err := clientConfigPath()
	if err != nil {
		return "", err
	}

	return filepath.Join(configPath, "known_hosts"), nil
}

func loadKnownHosts() error {
	path, err := knownHostsPath()
	if err != nil {
		return err
	}

	knownHosts.RemoveAll() // re-initialise cache just in case

	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to read known hosts: %v", err)
	}

	n := 0
	for line := range bytes.Lines(b) {
		n++
		line = bytes.TrimRight(line, "\r\n")
		if len(line) == 0 {
			continue
		}

		host, fp, ok := bytes.Cut(line, []byte(" "))
		if !ok {
			return fmt.Errorf("malformed known hosts entry on line %d of %s", n, path)
		}

		// TODO: it would be worth validating the host and fingerprint
		knownHosts.Set(string(host), string(fp))
	}

	return nil
}

// storeKnownHost pins host to fp, adding it to the known hosts file.
func storeKnownHost(host, fp string) error {
	path, err := knownHostsPath()
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("failed to create config directory: %v", err)
	}

	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("failed to open known hosts: %v", err)
	}

	if _, err := fmt.Fprintf(f, "%s %s\n", host, fp); err != nil {
		f.Close()
		return fmt.Errorf("failed to write known hosts: %v", err)
	}

	if err := f.Close(); err != nil {
		return fmt.Errorf("failed to write known hosts: %v", err)
	}

	knownHosts.Set(host, fp)

	return nil
}

// identityPath is where the client's private key is kept.
func identityPath() (string, error) {
	configPath, err := clientConfigPath()
	if err != nil {
		return "", err
	}

	return filepath.Join(configPath, "id_ed25519"), nil
}

// identity returns a certificate for the client's key, creating the key the
// first time. The certificate is made fresh each time, since only the key
// decides who the client is.
func identity() (tls.Certificate, error) {
	key, err := loadKey()
	if err != nil {
		return tls.Certificate{}, err
	}

	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "litolchess"},
		NotBefore:    time.Now(),
		NotAfter:     time.Now().AddDate(100, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}

	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("failed to create certificate: %v", err)
	}

	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

// loadKey reads the client's private key, generating and storing one if
// there isn't one yet.
func loadKey() (ed25519.PrivateKey, error) {
	path, err := identityPath()
	if err != nil {
		return nil, err
	}

	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return createKey(path)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read identity: %v", err)
	}

	block, _ := pem.Decode(b)
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, fmt.Errorf("malformed identity in %s", path)
	}

	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("malformed identity in %s", path)
	}

	key, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("identity in %s is not an ed25519 key", path)
	}

	return key, nil
}

// createKey generates a private key and writes it to path, which must not
// already exist.
func createKey(path string) (ed25519.PrivateKey, error) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("failed to generate identity: %v", err)
	}

	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("failed to encode identity: %v", err)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("failed to create config directory: %v", err)
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("failed to create identity: %v", err)
	}

	if err := pem.Encode(f, &pem.Block{Type: "PRIVATE KEY", Bytes: der}); err != nil {
		f.Close()
		return nil, fmt.Errorf("failed to write identity: %v", err)
	}

	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("failed to write identity: %v", err)
	}

	return key, nil
}
