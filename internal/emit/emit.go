// SPDX-License-Identifier: MIT

// Package emit writes the records of server start and client run on a
// goroutine of their own.
//
// Those records are made on goroutines of go-ieee20305 that serve every
// device or the whole agent: the requests, the event writer, the notifier,
// in-band registration. None of them may wait for the output: a stdout
// that takes nothing (a pipe whose reader stopped, a paused terminal)
// would stop them all. A Writer takes a record without blocking and one
// goroutine writes it; a record that finds the queue full is dropped and
// counted, and an events_dropped record with the count is written before
// the next record.
package emit

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/otfabric/ieee20305ctl/internal/format"
	"github.com/otfabric/ieee20305ctl/internal/types"
)

// Size is the number of records that wait for the output; DrainTimeout
// bounds the wait for them in Close. Variables for the tests.
var (
	Size         = 1024
	DrainTimeout = 2 * time.Second
)

// Writer writes records to a StreamWriter on a goroutine of its own.
type Writer struct {
	out    *format.StreamWriter
	events chan item
	stop   chan struct{} // closed by Close: write what is queued, then end
	done   chan struct{} // closed when the writer has ended

	pending   atomic.Int64 // dropped since the last record queued
	dropped   atomic.Int64 // dropped in all
	queued    atomic.Int64
	written   atomic.Int64
	abandoned atomic.Bool // Close gave up waiting: write nothing more
	closeOnce sync.Once
	unwritten int64

	mu  sync.Mutex
	err error // the first error of out
}

type item struct {
	e       *types.Event
	dropped int64
}

// New starts the writer of out.
func New(out *format.StreamWriter) *Writer {
	w := &Writer{out: out, events: make(chan item, Size), stop: make(chan struct{}), done: make(chan struct{})}
	go w.run()
	return w
}

// Write queues e without blocking. Several goroutines may call it at once;
// e must not be changed afterwards.
func (w *Writer) Write(e *types.Event) {
	n := w.pending.Swap(0)
	select {
	case w.events <- item{e: e, dropped: n}:
		w.queued.Add(1)
	default:
		w.pending.Add(n + 1)
		w.dropped.Add(1)
	}
}

func (w *Writer) run() {
	defer close(w.done)
	for {
		var it item
		select {
		case it = <-w.events:
		case <-w.stop:
			select {
			case it = <-w.events:
			default:
				if n := w.pending.Swap(0); n > 0 && !w.abandoned.Load() {
					w.write(Dropped(n, time.Now().UTC()))
				}
				return
			}
		}
		if w.abandoned.Load() {
			return
		}
		if it.dropped > 0 {
			w.write(Dropped(it.dropped, it.e.Time))
		}
		w.write(it.e)
		w.written.Add(1)
	}
}

// write writes e unless out has failed: then nothing more is written, and
// Close returns the error.
func (w *Writer) write(e *types.Event) {
	w.mu.Lock()
	failed := w.err != nil
	w.mu.Unlock()
	if failed {
		return
	}
	if err := w.out.Write(e); err != nil {
		w.mu.Lock()
		w.err = err
		w.mu.Unlock()
	}
}

// Dropped is the events_dropped record of n records not written, at t.
func Dropped(n int64, t time.Time) *types.Event {
	return &types.Event{Time: t, Kind: "events_dropped", Dropped: n,
		Message: fmt.Sprintf("%d records not written: the output did not keep up", n)}
}

// Close writes the queued records, waiting at most DrainTimeout, and
// returns the number of records not written (dropped, or still queued when
// the wait ended) and the first error of the output. Call it once no more
// records are written; later calls return the same.
func (w *Writer) Close() (int64, error) {
	w.closeOnce.Do(func() {
		close(w.stop)
		t := time.NewTimer(DrainTimeout)
		defer t.Stop()
		select {
		case <-w.done:
		case <-t.C:
			w.abandoned.Store(true)
		}
		w.unwritten = w.dropped.Load() + w.queued.Load() - w.written.Load()
	})
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.unwritten, w.err
}
