// SPDX-License-Identifier: MIT

package site

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	ieee20305 "github.com/otfabric/go-ieee20305"

	"github.com/otfabric/ieee20305ctl/internal/types"
)

// An event_status record is written once the server has stored the
// event's new status (go-ieee20305 v0.12.0): a read of the event from the
// record's callback finds that status. Before, the record came before the
// write, and the read found the status before it.
func TestEventStatusRecordAfterTheWrite(t *testing.T) {
	seedFile := filepath.Join(t.TempDir(), "seed.yaml")
	if err := os.WriteFile(seedFile, []byte(`programs:
  - description: P
    primacy: 1
    controls:
      - description: Soon
        set:
          opModMaxLimW: 50
        start: 1s
        duration: 1h
`), 0o600); err != nil {
		t.Fatal(err)
	}
	seed, err := LoadSeed(seedFile)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var (
		mu     sync.Mutex
		s      *Site
		ready  = make(chan struct{})
		active = make(chan string, 1)
	)
	events := func(e *types.Event) {
		if e.Kind != "event_status" || e.Status != "Active" {
			return
		}
		<-ready
		mu.Lock()
		site := s
		mu.Unlock()
		x, _, err := site.Get(ctx, "/derp/1/derc/1")
		if err != nil {
			x = err.Error()
		}
		select {
		case active <- x:
		default:
		}
	}
	site, err := New(ctx, Options{Profile: "ieee20305", Edition: ieee20305.Edition2023, Events: events}, seed)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = site.Close() }()
	mu.Lock()
	s = site
	mu.Unlock()
	close(ready)
	select {
	case x := <-active:
		if !strings.Contains(x, "<currentStatus>1</currentStatus>") {
			t.Errorf("the control when its Active record is written:\n%s", x)
		}
	case <-ctx.Done():
		t.Fatal("no event_status record of Active")
	}
}
