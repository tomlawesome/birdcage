package main

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/agentkind"
	"github.com/tomlawesome/birdcage/internal/enrol"
	"github.com/tomlawesome/birdcage/internal/phonealert"
	"github.com/tomlawesome/birdcage/internal/store"
	"github.com/tomlawesome/birdcage/internal/tlsconfig"
)

// A deploy token reused while birdcage is stopping still raises its alert:
// the servers have not finished until the open enrolment request has, and only
// then are phone alerts stopped.
func TestServeWaitsForAnEnrolmentInFlight(t *testing.T) {
	database, birdcageCA := openTestDB(t), testCA(t)
	sent := make(chan struct{}, 8)
	ntfy := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { sent <- struct{}{} }))
	defer ntfy.Close()
	env := ntfySettings(t, ntfy.URL)
	loaded, err := phonealert.Load(func(n string) string { return env[n] })
	if err != nil {
		t.Fatal(err)
	}
	alerts := startPhoneAlerts(loaded.Config, true, database, "", discardLog())

	raw, _, err := store.MintEnrolmentSession(t.Context(), database, "a", "l", agentkind.Honeypot, "", "", nil, "", "", time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := store.FirstContact(t.Context(), database, store.HashToken(raw), time.Now()); err != nil {
		t.Fatal(err)
	}

	handler := enrol.NewHandler(database, birdcageCA, "", nil, discardLog(), enrol.WithAlerts(alerts))
	started, release := make(chan struct{}), make(chan struct{})
	held := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		handler.ServeHTTP(w, r)
	})
	certSource := httptest.NewTLSServer(http.NotFoundHandler())
	defer certSource.Close()
	enrolServer := &http.Server{Addr: freeLoopbackAddr(t), Handler: held, TLSConfig: &tls.Config{Certificates: certSource.TLS.Certificates, MinVersion: tls.VersionTLS13}}
	dashboard := &http.Server{Addr: freeLoopbackAddr(t), Handler: http.NotFoundHandler()}

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	done := make(chan error, 1)
	go func() {
		done <- serveAll(ctx, stop, dashboard, tlsconfig.ModePlainLoopbackTCP, "", nil, enrolServer, discardLog(), discardLog(), discardLog(), discardLog())
	}()
	waitUntilDialable(t, enrolServer.Addr)

	go func() {
		resp, err := certSource.Client().Post("https://"+enrolServer.Addr+"/enrol/hello", "application/json", strings.NewReader(`{"token":"`+raw+`"}`))
		if err == nil {
			_ = resp.Body.Close()
		}
	}()
	<-started
	stop()
	select {
	case err := <-done:
		t.Errorf("serving ended with an enrolment request still open: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	if !t.Failed() {
		if err := <-done; err != nil {
			t.Fatalf("serveAll: %v", err)
		}
	}
	stopPhoneAlerts(alerts, discardLog())
	if len(sent) != 1 {
		t.Errorf("%d alerts sent for the reused deploy token, want 1", len(sent))
	}
}
