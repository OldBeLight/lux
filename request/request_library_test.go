package request

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRequestWithOptionsUsesProxy(t *testing.T) {
	var proxied bool
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied = true
		if r.URL.String() != "http://example.test/video" {
			t.Fatalf("proxy saw URL %q, want absolute target URL", r.URL.String())
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok")
	}))
	defer proxy.Close()

	res, err := RequestWithOptions(http.MethodGet, "http://example.test/video", nil, nil, Options{
		RetryTimes: 1,
		Proxy:      proxy.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()

	if !proxied {
		t.Fatal("request did not go through proxy")
	}
}

func TestRequestWithOptionsUsesContext(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("request reached server after context was canceled")
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	res, err := RequestWithOptions(http.MethodGet, server.URL, nil, nil, Options{
		RetryTimes: 1,
		Context:    ctx,
	})
	if res != nil {
		res.Body.Close()
	}
	if err == nil {
		t.Fatal("RequestWithOptions() error = nil, want canceled context error")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("RequestWithOptions() error = %v, want context.Canceled", err)
	}
}

func TestRequestRetryWaitStopsImmediatelyOnContextCancellation(t *testing.T) {
	started := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		started <- struct{}{}
		http.Error(w, "retry", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := RequestWithOptions(http.MethodGet, server.URL, nil, nil, Options{
			RetryTimes: 5,
			Context:    ctx,
		})
		done <- err
	}()
	<-started
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("RequestWithOptions() error = %v, want context.Canceled", err)
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("request retry backoff ignored context cancellation")
	}
}

func TestWithOptionsWaiterCanCancelWithoutWaitingForAnotherExtraction(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	firstDone := make(chan error, 1)
	go func() {
		firstDone <- WithOptions(Options{Context: context.Background()}, func() error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	started := time.Now()
	err := WithOptions(Options{Context: ctx}, func() error {
		t.Fatal("canceled waiter entered scoped request options")
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("WithOptions() error = %v, want context.Canceled", err)
	}
	if time.Since(started) > 100*time.Millisecond {
		t.Fatal("canceled scoped-options waiter blocked behind another extraction")
	}
	close(release)
	if err := <-firstDone; err != nil {
		t.Fatal(err)
	}
}

func TestWithOptionsRestoresPreviousOptions(t *testing.T) {
	SetOptions(Options{RetryTimes: 3, Cookie: "a=b", UserAgent: "before", Refer: "https://before.example", Proxy: "http://proxy-before", Debug: true})

	err := WithOptions(Options{RetryTimes: 1, UserAgent: "inside"}, func() error {
		optionsMu.Lock()
		defer optionsMu.Unlock()
		current := currentOptionsUnlocked()
		if current.UserAgent != "inside" || current.RetryTimes != 1 {
			t.Fatalf("scoped options = %#v", current)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	optionsMu.Lock()
	defer optionsMu.Unlock()
	current := currentOptionsUnlocked()
	if current.UserAgent != "before" || current.Cookie != "a=b" || current.Proxy != "http://proxy-before" || !current.Debug {
		t.Fatalf("options were not restored: %#v", current)
	}
}
