// SPDX-License-Identifier: MIT

package client

import (
	"bytes"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/otfabric/ieee20305ctl/internal/emit"
	"github.com/otfabric/ieee20305ctl/internal/format"
)

// fakeAgent is an agent whose Close waits for release. Its callbacks still
// running end after `ends` reads of AbandonedCallbacks (never when 0).
type fakeAgent struct {
	release   chan struct{}
	abandoned int
	ends      int32
	reads     atomic.Int32
	dropped   uint64
}

func (f *fakeAgent) Close() { <-f.release }
func (f *fakeAgent) AbandonedCallbacks() int {
	if f.ends > 0 && f.reads.Add(1) >= f.ends {
		return 0
	}
	return f.abandoned
}
func (f *fakeAgent) DroppedObservations() uint64 { return f.dropped }

// An agent whose Close does not return is abandoned after closeTimeout,
// and said so; callbacks still running are waited for within the same
// bound and counted if they do not end; the agent's dropped records are
// reported.
func TestCloseAgentIsBounded(t *testing.T) {
	old := closeTimeout
	closeTimeout = 100 * time.Millisecond
	t.Cleanup(func() { closeTimeout = old })
	for _, tc := range []struct {
		a      *fakeAgent
		want   string
		absent string
	}{
		{&fakeAgent{release: make(chan struct{})}, "the agent did not stop within 100ms; its work is abandoned", ""},
		{&fakeAgent{release: make(chan struct{}), abandoned: 3}, "3 callbacks of the agent were still running and are abandoned", ""},
		{&fakeAgent{release: make(chan struct{}), abandoned: 1, ends: 3}, "", "abandoned"},
		{&fakeAgent{release: make(chan struct{}), dropped: 4}, `"dropped":4`, "abandoned"},
	} {
		if tc.a.abandoned > 0 || tc.a.dropped > 0 {
			close(tc.a.release)
		}
		var buf bytes.Buffer
		w := emit.New(format.NewStreamWriter(&buf, format.FormatJSON))
		start := time.Now()
		closeAgent(tc.a, w)
		if d := time.Since(start); d > 2*time.Second {
			t.Fatalf("closeAgent waited %s", d)
		}
		if _, err := w.Close(); err != nil {
			t.Fatal(err)
		}
		out := buf.String()
		if tc.want != "" && !strings.Contains(out, tc.want) {
			t.Errorf("records: %s, want %q", out, tc.want)
		}
		if tc.absent != "" && strings.Contains(out, tc.absent) {
			t.Errorf("records: %s, want no %q", out, tc.absent)
		}
		if tc.a.dropped > 0 && !strings.Contains(out, `"observations_dropped"`) {
			t.Errorf("records: %s, want observations_dropped", out)
		}
		if tc.a.abandoned == 0 && tc.a.dropped == 0 {
			close(tc.a.release)
		}
	}
}
