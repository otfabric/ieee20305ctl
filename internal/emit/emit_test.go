// SPDX-License-Identifier: MIT

package emit

import (
	"bytes"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/otfabric/ieee20305ctl/internal/format"
	"github.com/otfabric/ieee20305ctl/internal/types"
)

// gated takes nothing until open is closed.
type gated struct {
	open chan struct{}
	mu   sync.Mutex
	b    bytes.Buffer
}

func (g *gated) Write(p []byte) (int, error) {
	<-g.open
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.b.Write(p)
}

func (g *gated) String() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.b.String()
}

func setSize(t *testing.T, size int, drain time.Duration) {
	t.Helper()
	oldSize, oldDrain := Size, DrainTimeout
	Size, DrainTimeout = size, drain
	t.Cleanup(func() { Size, DrainTimeout = oldSize, oldDrain })
}

func event(kind string) *types.Event { return &types.Event{Time: time.Now().UTC(), Kind: kind} }

// Records that find the queue full are dropped and counted; the count is
// written before the next record, and at the end.
func TestWriterDropsAndCounts(t *testing.T) {
	setSize(t, 2, 5*time.Second)
	g := &gated{open: make(chan struct{})}
	w := New(format.NewStreamWriter(g, format.FormatJSON))
	start := time.Now()
	w.Write(event("first")) // the writer takes it and waits on the output
	deadline := time.Now().Add(5 * time.Second)
	for len(w.events) != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	w.Write(event("a"))
	w.Write(event("b"))
	w.Write(event("lost-1")) // the queue is full
	w.Write(event("lost-2"))
	if d := time.Since(start); d > time.Second {
		t.Fatalf("Write waited %s for the output", d)
	}
	close(g.open)
	// Once the queue has room again, the next record carries the count.
	for len(w.events) != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	w.Write(event("c"))
	n, err := w.Close()
	if err != nil {
		t.Fatal(err)
	}
	out := g.String()
	if strings.Contains(out, "lost-1") || strings.Contains(out, "lost-2") {
		t.Errorf("dropped records were written: %s", out)
	}
	if !strings.Contains(out, `"dropped":2`) || !strings.Contains(out, "2 records not written: the output did not keep up") {
		t.Errorf("no count of the dropped records: %s", out)
	}
	if i, j := strings.Index(out, `"dropped":2`), strings.Index(out, `"event":"c"`); i < 0 || j < i {
		t.Errorf("the count does not precede the next record: %s", out)
	}
	if n != 2 {
		t.Errorf("Close: %d not written, want 2", n)
	}
	if again, _ := w.Close(); again != n {
		t.Errorf("a second Close: %d, want %d", again, n)
	}
}

// Close waits at most DrainTimeout for an output that takes nothing, and
// counts what was not written.
func TestWriterCloseIsBounded(t *testing.T) {
	setSize(t, 8, 50*time.Millisecond)
	g := &gated{open: make(chan struct{})}
	defer close(g.open)
	w := New(format.NewStreamWriter(g, format.FormatJSON))
	for range 3 {
		w.Write(event("x"))
	}
	start := time.Now()
	n, err := w.Close()
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("Close waited %s", d)
	}
	if err != nil || n != 3 {
		t.Errorf("Close: %d not written, %v; want 3", n, err)
	}
}

type failing struct{ calls int }

func (f *failing) Write([]byte) (int, error) {
	f.calls++
	return 0, errors.New("broken pipe")
}

// After the output fails nothing more is written, and Close returns the
// error.
func TestWriterOutputFails(t *testing.T) {
	f := &failing{}
	w := New(format.NewStreamWriter(f, format.FormatJSON))
	w.Write(event("a"))
	w.Write(event("b"))
	_, err := w.Close()
	if err == nil || !strings.Contains(err.Error(), "broken pipe") {
		t.Fatalf("Close: %v", err)
	}
	if f.calls != 1 {
		t.Errorf("%d writes after the output failed", f.calls-1)
	}
}

// Records dropped after the last one queued are counted at the end.
func TestWriterCountsAtTheEnd(t *testing.T) {
	setSize(t, 1, 5*time.Second)
	g := &gated{open: make(chan struct{})}
	w := New(format.NewStreamWriter(g, format.FormatJSON))
	w.Write(event("first"))
	deadline := time.Now().Add(5 * time.Second)
	for len(w.events) != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	w.Write(event("a"))
	w.Write(event("lost"))
	close(g.open)
	n, err := w.Close()
	if err != nil || n != 1 {
		t.Fatalf("Close: %d not written, %v; want 1", n, err)
	}
	if out := g.String(); strings.Contains(out, "lost") || !strings.Contains(out, `"dropped":1`) {
		t.Errorf("the record dropped last is not counted at the end: %s", out)
	}
}
