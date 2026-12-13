package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"go.uber.org/zap"

	"github.com/jamieyoung5/littolchess/internal/protocol"
	"github.com/jamieyoung5/littolchess/internal/server"
)

func main() {
	// Without a config dir the defaults fall back to the working directory.
	dir, _ := os.UserConfigDir()
	dir = filepath.Join(dir, "littolchess-server")

	addr := flag.String("addr", ":8080", "address to listen on")
	certPath := flag.String("cert", filepath.Join(dir, "cert.pem"), "TLS certificate, created with -key if neither exists")
	keyPath := flag.String("key", filepath.Join(dir, "key.pem"), "TLS private key")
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

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal("listen", zap.String("addr", *addr), zap.Error(err))
	}

	srv := &http.Server{
		Handler:           server.Route(log),
		ReadHeaderTimeout: 5 * time.Second,
		TLSConfig: &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS13,
		},
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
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
