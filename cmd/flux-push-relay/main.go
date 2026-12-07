// flux-push-relay runs the optional, single-laptop Flux APNs relay.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"syscall"
	"time"

	"flux/internal/pushrelay"
)

func readPrivate(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("could not open private credential file")
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 {
		return nil, errors.New("private credential must be a regular owner-only file (0400 or 0600)")
	}
	const maxSize = 64 << 10
	data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil || len(data) == 0 || len(data) > maxSize {
		return nil, errors.New("empty, oversized or unreadable private credential file")
	}
	return data, nil
}

func run() error {
	listen := flag.String("listen", "127.0.0.1:8443", "HTTPS listen address")
	environment := flag.String("environment", "", "APNs environment (sandbox or production; required)")
	teamID := flag.String("team-id", "", "Apple developer team ID")
	keyID := flag.String("key-id", "", "APNs signing key ID")
	apnsKey := flag.String("apns-key-file", "", "private Apple APNs .p8 file")
	bearerFile := flag.String("bearer-file", "", "private authorized laptop bearer file")
	certFile := flag.String("tls-cert-file", "", "relay HTTPS certificate chain PEM file")
	keyFile := flag.String("tls-key-file", "", "private relay HTTPS key PEM file")
	flag.Parse()
	if flag.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	addr, err := netip.ParseAddrPort(*listen)
	if err != nil || addr.Port() == 0 || addr.Addr().Unmap().IsUnspecified() || addr.Addr().IsMulticast() {
		return errors.New("listen must name a specific interface IP and port")
	}
	p8, err := readPrivate(*apnsKey)
	if err != nil {
		return fmt.Errorf("APNs key: %w", err)
	}
	bearer, err := readPrivate(*bearerFile)
	if err != nil {
		return fmt.Errorf("laptop bearer: %w", err)
	}
	h, err := pushrelay.New(*environment, *teamID, *keyID, p8, bearer)
	clear(p8)
	clear(bearer)
	if err != nil {
		return err
	}
	key, err := readPrivate(*keyFile)
	if err != nil {
		return fmt.Errorf("TLS key: %w", err)
	}
	chain, err := os.ReadFile(*certFile)
	if err != nil {
		return errors.New("could not read TLS certificate chain")
	}
	cert, err := tls.X509KeyPair(chain, key)
	clear(key)
	if err != nil {
		return errors.New("invalid TLS certificate/key pair")
	}
	srv := &http.Server{
		Addr:              *listen,
		Handler:           h,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}},
		ReadHeaderTimeout: 4 * time.Second,
		ReadTimeout:       8 * time.Second,
		WriteTimeout:      18 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    8 << 10,
		ErrorLog:          log.New(io.Discard, "", 0), // No raw request, TLS, or client diagnostics.
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan struct{})
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
		close(done)
	}()
	if err := srv.ListenAndServeTLS("", ""); !errors.Is(err, http.ErrServerClosed) {
		return errors.New("could not serve HTTPS; check listen address and port")
	}
	<-done
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
