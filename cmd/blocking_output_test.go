// SPDX-License-Identifier: MIT

package cmd

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// gatedOutput is a standard output that takes nothing until open is called,
// as a pipe whose reader stopped or a paused terminal.
type gatedOutput struct {
	gate chan struct{}
	once sync.Once
	mu   sync.Mutex
	b    bytes.Buffer
}

func newGatedOutput(t *testing.T) *gatedOutput {
	w := &gatedOutput{gate: make(chan struct{})}
	t.Cleanup(w.open)
	return w
}

func (w *gatedOutput) Write(p []byte) (int, error) {
	<-w.gate
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func (w *gatedOutput) open() { w.once.Do(func() { close(w.gate) }) }

// TestC01ServerBlockingStandardOutput: while standard output takes nothing,
// server start still listens and answers every device (each request is a
// record with --log-requests), and once interrupted it stops within its
// bounds and names the records it did not write. Against v0.9.0 it fails:
// every record waited for standard output under one lock, so the server
// did not get past its first record.
func TestC01ServerBlockingStandardOutput(t *testing.T) {
	dir := t.TempDir()
	pki := filepath.Join(dir, "pki")
	must(t, 0, "cert", "generate", "--out", pki, "--devices", "2")
	seedFile := filepath.Join(dir, "seed.yaml")
	if err := os.WriteFile(seedFile, []byte(strings.ReplaceAll(seedYAML, "%PKI%", pki)), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()

	out := newGatedOutput(t)
	var errb bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan int, 1)
	go func() {
		done <- Run(ctx, []string{"server", "start", "--listen", addr, "--cert", pki + "/server.pem", "--key", pki + "/server.key",
			"--ca", pki + "/ca.pem", "--config", seedFile, "--log-requests", "--format", "json"}, strings.NewReader(""), out, &errb)
	}()
	t.Setenv("IEEE20305CTL_URL", "https://"+addr+"/dcap")
	t.Setenv("IEEE20305CTL_CERT", pki+"/device-1.pem")
	t.Setenv("IEEE20305CTL_KEY", pki+"/device-1.key")
	t.Setenv("IEEE20305CTL_CA", pki+"/ca.pem")

	deadline := time.Now().Add(15 * time.Second)
	for {
		r := run(t, "client", "dcap", "--timeout", "2s", "--format", "json")
		if r.code == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the server does not answer while its standard output takes nothing: exit %d: %s", r.code, r.stderr)
		}
		time.Sleep(100 * time.Millisecond)
	}
	for range 3 {
		must(t, 0, "client", "dcap", "--timeout", "5s", "--format", "json")
	}
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("server start exited %d: %s", code, errb.String())
		}
	case <-time.After(20 * time.Second):
		t.Fatal("server start does not stop while its standard output takes nothing")
	}
	if !strings.Contains(errb.String(), "records not written: the output did not keep up") {
		t.Errorf("the records not written are not named: %q", errb.String())
	}
}

// TestC01ClientRunBlockingStandardOutput: while standard output takes
// nothing, client run stops at the end of --duration, within its bounds,
// and names the records it did not write. Against v0.9.0 it fails: the
// agent's goroutine waited for standard output holding the lock that run
// takes before it returns.
func TestC01ClientRunBlockingStandardOutput(t *testing.T) {
	s := startSite(t, "")
	s.device(t, "1")
	out := newGatedOutput(t)
	var errb bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- Run(context.Background(), []string{"client", "run", "--pin", "111115", "--polls", "--poll-rate", "1s",
			"--duration", "3s", "--format", "json"}, strings.NewReader(""), out, &errb)
	}()
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("client run exited %d: %s", code, errb.String())
		}
	case <-time.After(30 * time.Second):
		t.Fatal("client run does not stop while its standard output takes nothing")
	}
	if !strings.Contains(errb.String(), "records not written: the output did not keep up") {
		t.Errorf("the records not written are not named: %q", errb.String())
	}
}

type brokenOutput struct{}

func (brokenOutput) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

// A standard output that fails makes client run exit 10
// (output_write_failed) once it stops.
func TestClientRunOutputFails(t *testing.T) {
	s := startSite(t, "")
	s.device(t, "1")
	var errb bytes.Buffer
	code := Run(context.Background(), []string{"client", "run", "--pin", "111115", "--duration", "1s", "--format", "json"},
		strings.NewReader(""), brokenOutput{}, &errb)
	if code != 10 || !strings.Contains(errb.String(), "broken pipe") {
		t.Errorf("client run exited %d: %s", code, errb.String())
	}
}
