// SPDX-License-Identifier: MIT

package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/otfabric/go-ieee20305/discovery"
	"github.com/otfabric/go-ieee20305/server"

	"github.com/otfabric/ieee20305ctl/internal/errs"
	"github.com/otfabric/ieee20305ctl/internal/format"
	"github.com/otfabric/ieee20305ctl/internal/types"
)

// fakeServer is a stoppable whose Close waits for release.
type fakeServer struct {
	release   chan struct{}
	abandoned int
	dropped   atomic.Uint64
}

func (f *fakeServer) Close() error {
	<-f.release
	return nil
}
func (f *fakeServer) AbandonedCallbacks() int { return f.abandoned }
func (f *fakeServer) Stats() server.Stats {
	return server.Stats{DroppedEventTransitions: f.dropped.Load()}
}

// records collects what stopping reports.
type records struct {
	mu sync.Mutex
	l  []*types.Event
}

func (r *records) add(e *types.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.l = append(r.l, e)
}

func (r *records) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var b strings.Builder
	for _, e := range r.l {
		fmt.Fprintf(&b, "%s %d %s\n", e.Kind, e.Dropped, e.Message)
	}
	return b.String()
}

func setDuration(t *testing.T, p *time.Duration, d time.Duration) {
	t.Helper()
	old := *p
	*p = d
	t.Cleanup(func() { *p = old })
}

// A server whose Close does not return is abandoned after closeTimeout,
// and said so; one that returns with callbacks still running has them
// counted.
func TestStoppingIsBounded(t *testing.T) {
	setDuration(t, &closeTimeout, 50*time.Millisecond)
	f := &fakeServer{release: make(chan struct{})}
	defer close(f.release)
	var r records
	start := time.Now()
	(&stopping{server: f}).run(r.add)
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("stopping waited %s", d)
	}
	if !strings.Contains(r.String(), "the server did not stop within 50ms; its background work is abandoned") {
		t.Errorf("records: %s", r.String())
	}

	g := &fakeServer{release: make(chan struct{}), abandoned: 2}
	close(g.release)
	var r2 records
	(&stopping{server: g}).run(r2.add)
	if !strings.Contains(r2.String(), "2 callbacks of the server were still running and are abandoned") {
		t.Errorf("records: %s", r2.String())
	}
}

// A request in progress delays the stop at most drainTimeout; its
// connection is then closed, and that is said.
func TestStoppingDrainIsBounded(t *testing.T) {
	setDuration(t, &drainTimeout, 100*time.Millisecond)
	entered, hold := make(chan struct{}), make(chan struct{})
	defer close(hold)
	hs := &http.Server{Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(entered)
		<-hold
	}), ReadHeaderTimeout: time.Second}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = hs.Serve(l) }()
	go func() {
		resp, err := http.Get("http://" + l.Addr().String() + "/")
		if err == nil {
			_ = resp.Body.Close()
		}
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the request did not arrive")
	}
	var r records
	start := time.Now()
	(&stopping{hs: hs}).run(r.add)
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("stopping waited %s", d)
	}
	if !strings.Contains(r.String(), "the requests in progress did not end within 100ms; their connections were closed") {
		t.Errorf("records: %s", r.String())
	}
}

// The event transitions the server dropped are reported as they grow, and
// once more when it stops.
func TestEventTransitionsDroppedReported(t *testing.T) {
	setDuration(t, &statsInterval, 10*time.Millisecond)
	f := &fakeServer{release: make(chan struct{})}
	close(f.release)
	var r records
	s := &stopping{server: f}
	s.watchStats(context.Background(), r.add)
	f.dropped.Store(2)
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(r.String(), "event_transitions_dropped 2 ") && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	f.dropped.Store(5)
	s.run(r.add)
	out := r.String()
	if strings.Count(out, "event_transitions_dropped") != 2 || !strings.Contains(out, "event_transitions_dropped 2 2 changes of event status not reported") ||
		!strings.Contains(out, "event_transitions_dropped 3 3 changes of event status not reported") {
		t.Errorf("records: %s", out)
	}
}

// server start writes its records through the queue: what it wrote is
// all there once it returns, and a stop with nothing abandoned reports
// nothing.
func TestStartWritesThroughTheQueue(t *testing.T) {
	certFile, keyFile := writePKI(t)
	c := startConfig{Listen: "127.0.0.1:0", Cert: certFile, Key: keyFile, CA: certFile, Profile: "ieee20305", Edition: "2023"}
	var out, stderr bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if _, err := c.run(ctx, format.NewStreamWriter(&out, format.FormatJSON), &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"listening"`) || strings.Contains(out.String(), "warning") || stderr.Len() != 0 {
		t.Errorf("stdout %s; stderr %s", out.String(), stderr.String())
	}
}

type brokenOutput struct{}

func (brokenOutput) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

// A standard output that fails makes server start fail with
// output_write_failed once it stops.
func TestStartOutputFails(t *testing.T) {
	certFile, keyFile := writePKI(t)
	c := startConfig{Listen: "127.0.0.1:0", Cert: certFile, Key: keyFile, CA: certFile, Profile: "ieee20305", Edition: "2023"}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err := c.run(ctx, format.NewStreamWriter(brokenOutput{}, format.FormatJSON), io.Discard)
	if e, ok := errs.As(err); !ok || e.Code != errs.CodeOutputWriteFailed {
		t.Fatalf("run: %v, want output_write_failed", err)
	}
}

type closer struct{ closed atomic.Bool }

func (c *closer) Close() error {
	c.closed.Store(true)
	return nil
}

// --advertise: a failed advertisement is a warning; one that started is
// recorded, and closed when the server stops.
func TestStartAdvertise(t *testing.T) {
	certFile, keyFile := writePKI(t)
	orig := advertise
	t.Cleanup(func() { advertise = orig })
	for _, fail := range []bool{true, false} {
		c := &closer{}
		advertise = func(context.Context, discovery.Service, discovery.AdvertiseOptions) (interface{ Close() error }, error) {
			if fail {
				return nil, errors.New("no multicast here")
			}
			return c, nil
		}
		cfg := startConfig{Listen: "127.0.0.1:0", Cert: certFile, Key: keyFile, CA: certFile, Profile: "ieee20305", Edition: "2023", Advertise: true}
		var out bytes.Buffer
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		_, err := cfg.run(ctx, format.NewStreamWriter(&out, format.FormatJSON), io.Discard)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case fail && !strings.Contains(out.String(), "DNS-SD advertisement: no multicast here"):
			t.Errorf("failed advertisement: %s", out.String())
		case !fail && (!strings.Contains(out.String(), `"advertised"`) || !c.closed.Load()):
			t.Errorf("advertisement: closed %v, %s", c.closed.Load(), out.String())
		}
	}
}
