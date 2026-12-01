package quantumbpm

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/QuantumBPM/quantum-go-sdk/v2/auth"
	"github.com/QuantumBPM/quantum-go-sdk/v2/variables"
	"github.com/QuantumBPM/quantum-go-sdk/v2/workers"
)

// emptyPolls serves polls that wait briefly and find no job, and counts the
// polls and the connections they came on.
func emptyPolls(t *testing.T) (srv *httptest.Server, polls, conns *atomic.Int64) {
	polls, conns = new(atomic.Int64), new(atomic.Int64)
	srv = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		polls.Add(1)
		time.Sleep(10 * time.Millisecond)
		w.WriteHeader(http.StatusNoContent)
	}))
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			conns.Add(1)
		}
	}
	srv.Start()
	t.Cleanup(srv.Close)
	return srv, polls, conns
}

// runWorker polls handlers task types through client until it made at least
// 10 polls per type.
func runWorker(t *testing.T, client *Client, handlers int, polls *atomic.Int64) {
	w := client.NewWorker(workers.Config{ClientID: "test"})
	for i := range handlers {
		w.Handle(fmt.Sprintf("type-%d", i), func(context.Context, *workers.Job) (variables.Vars, error) { return nil, nil })
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = w.Run(ctx)
	}()
	deadline := time.Now().Add(10 * time.Second)
	for polls.Load() < int64(10*handlers) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	if polls.Load() < int64(10*handlers) {
		t.Fatalf("%d polls, want at least %d", polls.Load(), 10*handlers)
	}
}

// A worker with many task types keeps one connection per waiting poll
// instead of dialing again after each poll returns.
func TestWorkerReusesAConnectionPerPoll(t *testing.T) {
	srv, polls, conns := emptyPolls(t)
	client, err := New(Config{BaseURL: srv.URL, ProjectID: uuid.New(), TokenProvider: auth.NewStaticTokenProvider("t")})
	if err != nil {
		t.Fatal(err)
	}
	const handlers = 50
	runWorker(t, client, handlers, polls)
	if n := conns.Load(); n > 2*handlers {
		t.Fatalf("%d connections for %d polls of %d task types, want at most %d", n, polls.Load(), handlers, 2*handlers)
	}
}

type countingTransport struct{ requests atomic.Int64 }

func (c *countingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	c.requests.Add(1)
	return http.DefaultTransport.RoundTrip(r)
}

// Config.HTTPClient carries the API requests.
func TestConfigHTTPClientSendsTheRequests(t *testing.T) {
	srv, polls, _ := emptyPolls(t)
	transport := &countingTransport{}
	client, err := New(Config{
		BaseURL:       srv.URL,
		ProjectID:     uuid.New(),
		TokenProvider: auth.NewStaticTokenProvider("t"),
		HTTPClient:    &http.Client{Transport: transport},
	})
	if err != nil {
		t.Fatal(err)
	}
	runWorker(t, client, 1, polls)
	if got, want := transport.requests.Load(), polls.Load(); got != want {
		t.Fatalf("%d requests through Config.HTTPClient, want all %d polls", got, want)
	}
}
