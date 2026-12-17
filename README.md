<div align="center">
    <h1>litolchess</h1>

[![CI](https://github.com/jamieyoung5/litolchess/actions/workflows/ci.yaml/badge.svg)](https://github.com/jamieyoung5/litolchess/actions/workflows/ci.yaml)
[![Go Reference](https://pkg.go.dev/badge/github.com/jamieyoung5/litolchess.svg)](https://pkg.go.dev/github.com/jamieyoung5/litolchess)

Chess in the terminal, played on your own machine or against other people over a server you run yourself.

</div>

## Features

- **Local play:** both sides on one keyboard, untimed or with a 3, 5 or 10 minute clock.
- **Online play:** join a server, see who's online, challenge them, and play with clocks, draw offers, takebacks and resignation.
- **Encrypted connections:** the client and server talk over TLS (websockets). The client remembers each server's key the first time it connects and refuses to connect if it changes, like SSH does.
- **Mouse and keyboard** support.

## Install

Download a binary for your platform from the [releases page](https://github.com/jamieyoung5/litolchess/releases), or install with Go 1.27 or newer:

```bash
go install github.com/jamieyoung5/litolchess/cmd/litolchess@latest         # the game
go install github.com/jamieyoung5/litolchess/cmd/litolchess-server@latest  # the server
```

## Playing

```bash
litolchess
```

Choose **local play** to play on this machine, or **join a server** and enter its address, port and the name you want to appear as. Press `ctrl-c` to quit.

The first time you join a server, its key is pinned. If the server later shows a different key, the client won't connect and tells you the key has changed. If you trust the change, e.g. the server was set up again, remove that server's line from `known_hosts` (see [Files](#files)).

## Running a server

```bash
litolchess-server
```

| Flag | Default | Description |
| --- | --- | --- |
| `-addr` | `:8080` | Address to listen on |
| `-cert` | `<config dir>/litolchess-server/cert.pem` | TLS certificate |
| `-key` | `<config dir>/litolchess-server/key.pem` | TLS private key |

If neither the certificate nor the key exists, the server creates a self-signed pair. On startup it logs its key's fingerprint, which you can share with players so they can check it against what their client pinned.

The server stops cleanly on `ctrl-c` or `SIGTERM`.

## Files

Both programs keep their files in your user config directory: `~/.config` on Linux, `~/Library/Application Support` on macOS and `%AppData%` on Windows.

| Path | Used by | Contents |
| --- | --- | --- |
| `litolchess/id_ed25519` | client | Your identity key. The server recognises you by it, so keep it to stay the same player across connections. |
| `litolchess/known_hosts` | client | Pinned server keys, one `host:port fingerprint` per line |
| `litolchess-server/cert.pem`, `key.pem` | server | The server's TLS certificate and key |

## Writing your own client

The messages exchanged between client and server are defined in the [`protocol`](https://pkg.go.dev/github.com/jamieyoung5/litolchess/protocol) package, which other Go programs can import.

## Development

```bash
make check       # go fmt, go vet and go test
make build       # build both binaries into bin/
make run         # run the game
make run-server  # run the server
make mocks       # regenerate test mocks (needs mockery v3)
```

## License

[MIT](LICENSE)
