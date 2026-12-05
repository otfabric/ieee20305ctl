// SPDX-License-Identifier: MIT

package client

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/otfabric/ieee20305ctl/internal/emit"
	"github.com/otfabric/ieee20305ctl/internal/format"
)

// fakeAgent is an agent whose Close waits for release.
type fakeAgent struct {
	release   chan struct{}
	abandoned int
}

func (f *fakeAgent) Close()                  { <-f.release }
func (f *fakeAgent) AbandonedCallbacks() int { return f.abandoned }

// An agent whose Close does not return is abandoned after closeTimeout,
// and said so; one that returns with callbacks still running has them
// counted.
func TestCloseAgentIsBounded(t *testing.T) {
	old := closeTimeout
	closeTimeout = 50 * time.Millisecond
	t.Cleanup(func() { closeTimeout = old })
	for _, tc := range []struct {
		a    *fakeAgent
		want string
	}{
		{&fakeAgent{release: make(chan struct{})}, "the agent did not stop within 50ms; its work is abandoned"},
		{&fakeAgent{release: make(chan struct{}), abandoned: 3}, "3 callbacks of the agent were still running and are abandoned"},
	} {
		if tc.a.abandoned > 0 {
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
		if !strings.Contains(buf.String(), tc.want) {
			t.Errorf("records: %s, want %q", buf.String(), tc.want)
		}
		if tc.a.abandoned == 0 {
			close(tc.a.release)
		}
	}
}
