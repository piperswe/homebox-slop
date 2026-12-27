package main

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestServeUntilCanceledBoundsActiveRequests(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	started := make(chan struct{})
	completed := make(chan struct{})
	server := &http.Server{Handler: http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		close(started)
		<-req.Context().Done()
		close(completed)
	})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- serveUntilCanceled(ctx, server, func() error { return server.Serve(ln) }, 50*time.Millisecond)
	}()
	go func() {
		client := &http.Client{Timeout: 2 * time.Second}
		res, err := client.Get("http://" + ln.Addr().String())
		if err == nil {
			_ = res.Body.Close()
		}
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("handler not started")
	}
	cancel()
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.DeadlineExceeded)
	case <-time.After(2 * time.Second):
		t.Fatal("HTTP shutdown exceeded its budget")
	}
	select {
	case <-completed:
	case <-time.After(2 * time.Second):
		t.Fatal("active connection was not closed")
	}
}

func TestServeUntilCanceledReturnsCleanlyWhenIdle(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server := &http.Server{Handler: http.NotFoundHandler()}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.NoError(t, serveUntilCanceled(ctx, server, func() error { return server.Serve(ln) }, time.Second))
}

func TestServeUntilCanceledWaitsForActiveRequest(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	started := make(chan struct{})
	release := make(chan struct{})
	shutdownStarted := make(chan struct{})
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		close(started)
		select {
		case <-release:
			w.WriteHeader(http.StatusNoContent)
		case <-req.Context().Done():
		}
	})}
	t.Cleanup(func() { _ = server.Close() })
	server.RegisterOnShutdown(func() { close(shutdownStarted) })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- serveUntilCanceled(ctx, server, func() error { return server.Serve(ln) }, 2*time.Second)
	}()
	type result struct {
		status int
		err    error
	}
	requestDone := make(chan result, 1)
	go func() {
		client := &http.Client{Timeout: 3 * time.Second}
		res, err := client.Get("http://" + ln.Addr().String())
		if err != nil {
			requestDone <- result{err: err}
			return
		}
		defer func() { _ = res.Body.Close() }()
		requestDone <- result{status: res.StatusCode}
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("handler not started")
	}
	cancel()
	select {
	case <-shutdownStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown not started")
	}
	select {
	case err := <-done:
		t.Fatalf("shutdown returned before active request completed: %v", err)
	default:
	}
	close(release)
	select {
	case res := <-requestDone:
		require.NoError(t, res.err)
		require.Equal(t, http.StatusNoContent, res.status)
	case <-time.After(3 * time.Second):
		t.Fatal("active request did not complete")
	}
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown did not complete")
	}
}
