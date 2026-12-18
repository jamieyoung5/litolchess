# litolchess

A chess game for the terminal. You can play someone sitting next to you, or connect to a server and play people there.

## Install

Grab a binary from the [releases page](https://github.com/jamieyoung5/litolchess/releases), or with Go 1.27+:

```bash
go install github.com/jamieyoung5/litolchess/cmd/litolchess@latest
go install github.com/jamieyoung5/litolchess/cmd/litolchess-server@latest
```

## Usage

Run `litolchess` to play. Run `litolchess-server` to host a server, which listens on port 8080 by default (`-addr` to change it). Games and challenges survive a restart (`-data` sets where they are saved), and a player who disconnects has two minutes to come back before they forfeit their games and lose their challenges.

## License

MIT
