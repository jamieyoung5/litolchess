package main

import (
	"context"
	"errors"
	"flag"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"go.uber.org/zap"

	"github.com/jamieyoung5/litolchess/internal/server"
	"github.com/jamieyoung5/litolchess/protocol"
)

func main() {
	// Without a config dir the defaults fall back to the working directory.
	dir, _ := os.UserConfigDir()
	dir = filepath.Join(dir, "litolchess-server")

	addr := flag.String("addr", ":8080", "address to listen on")
	certPath := flag.String("cert", filepath.Join(dir, "cert.pem"), "TLS certificate, created with -key if neither exists")
	keyPath := flag.String("key", filepath.Join(dir, "key.pem"), "TLS private key")
	gamesPath := flag.String("games", filepath.Join(dir, "games.log"), "where games in progress are saved")
	flag.Parse()

	log, err := zap.NewProduction()
	if err != nil {
		panic(err)
	}
	defer log.Sync()

	cert, err := server.LoadCert(*certPath, *keyPath)
	if err != nil {
		log.Fatal("certificate", zap.Error(err))
	}

	saved, err := server.Persist(*gamesPath)
	if err != nil {
		log.Fatal("games", zap.Error(err))
	}
	defer func() {
		if err := saved.Close(); err != nil {
			log.Error("saving games", zap.Error(err))
		}
	}()

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal("listen", zap.String("addr", *addr), zap.Error(err))
	}

	srv := &http.Server{
		Handler:           server.Route(log),
		ReadHeaderTimeout: 5 * time.Second,
		TLSConfig:         server.TLSConfig(cert),
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()

		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	// Players can check this against what their client pinned.
	log.Info("listening",
		zap.String("addr", ln.Addr().String()),
		zap.String("fingerprint", protocol.Fingerprint(cert.Leaf)),
	)

	if err := srv.ServeTLS(ln, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal("serve", zap.Error(err))
	}

	log.Info("stopped")
}
