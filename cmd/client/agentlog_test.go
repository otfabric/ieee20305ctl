// SPDX-License-Identifier: MIT

package client

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/otfabric/ieee20305ctl/internal/conn"
	"github.com/otfabric/ieee20305ctl/internal/emit"
	"github.com/otfabric/ieee20305ctl/internal/format"
)

// Only the agent's reports of a failed start become records.
func TestAgentLog(t *testing.T) {
	var buf bytes.Buffer
	w := emit.New(format.NewStreamWriter(&buf, format.FormatJSON))
	l := agentLog{w: w}
	l.Debugf("debug %d", 1)
	l.Infof("info %d", 2)
	l.Warnf("poll failed: %v", "x")
	l.Errorf("other: %v", "y")
	l.Warnf("start failed; again in %v: %v", "1s", "503")
	l.Errorf("cannot start: %v", "certificate")
	if n, err := w.Close(); n != 0 || err != nil {
		t.Fatalf("Close: %d not written, %v", n, err)
	}
	out := buf.String()
	if strings.Count(out, "\n") != 2 || strings.Count(out, `"start_failed"`) != 2 || !strings.Contains(out, "503") || !strings.Contains(out, "certificate") {
		t.Errorf("records: %s", out)
	}
}

// The bound of a command's lists counts every document read.
func TestCount(t *testing.T) {
	d := &conn.Device{}
	if err := count(d, "/x", maxListed); err != nil {
		t.Fatal(err)
	}
	if err := count(d, "/x", 1); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Errorf("count beyond maxListed: %v", err)
	}
}

// A failed poll is always a record; a poll only with --polls.
func TestAgentMetricsPolls(t *testing.T) {
	for _, polls := range []bool{false, true} {
		var buf bytes.Buffer
		w := emit.New(format.NewStreamWriter(&buf, format.FormatJSON))
		m := agentMetrics{w: w, polls: polls}
		m.OnPoll(1500*time.Microsecond, nil)
		m.OnPoll(time.Millisecond, errors.New("503"))
		if _, err := w.Close(); err != nil {
			t.Fatal(err)
		}
		out := buf.String()
		if !strings.Contains(out, `"poll_failed"`) || !strings.Contains(out, "503") || strings.Contains(out, `"event":"poll"`) != polls {
			t.Errorf("polls %v: %s", polls, out)
		}
	}
}
