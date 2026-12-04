// SPDX-License-Identifier: MIT

package site

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	ieee20305 "github.com/otfabric/go-ieee20305"

	"github.com/otfabric/ieee20305ctl/internal/errs"
)

// ServeControl replaces a socket a server left behind, and refuses (and
// keeps) anything else at its path.
func TestServeControlPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix sockets as files")
	}
	dir, err := os.MkdirTemp("", "i2s") // a socket path must be short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &Site{}

	stale := filepath.Join(dir, "stale.sock")
	l, err := net.Listen("unix", stale)
	if err != nil {
		t.Fatal(err)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	_ = l.Close()
	if err := s.ServeControl(ctx, stale); err != nil {
		t.Fatalf("a stale socket was not replaced: %v", err)
	}

	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.ServeControl(ctx, file); err == nil {
		t.Error("a regular file at the path was replaced")
	}
	if data, _ := os.ReadFile(file); string(data) != "keep" {
		t.Errorf("the file was changed: %q", data)
	}
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.ServeControl(ctx, sub); err == nil {
		t.Error("a directory at the path was replaced")
	}
	if _, err := os.Stat(sub); err != nil {
		t.Errorf("the directory: %v", err)
	}
}

// The errors of go-ieee20305's Admin reach the operator as kinds and codes
// of docs/exitcodes.md. A change that waited for its device, list or
// resource until its context ended (ErrUnavailable, v0.14.0), or that
// conflicts with a change in progress (ErrConflict), is refused: exit 6,
// not an internal failure.
func TestReplyError(t *testing.T) {
	for _, tc := range []struct {
		err        error
		kind, code string
		exit       int
	}{
		{fmt.Errorf("%w: server: waiting for device 1: %w", ieee20305.ErrUnavailable, context.DeadlineExceeded),
			string(errs.KindNegative), errs.CodeUnavailable, 6},
		{fmt.Errorf("%w: server: device 1 is uncertain since a change of it did not finish", ieee20305.ErrUnavailable),
			string(errs.KindNegative), errs.CodeUnavailable, 6},
		{fmt.Errorf("%w: server: device 1 is wanted by code that holds it", ieee20305.ErrConflict),
			string(errs.KindNegative), errs.CodeConflict, 6},
		{fmt.Errorf("%w: /derp/9", ieee20305.ErrNotFound), string(errs.KindInvalidInput), errs.CodeUnknownResource, 3},
		{fmt.Errorf("%w: a bad set", ieee20305.ErrInvalid), string(errs.KindInvalidInput), errs.CodeInvalidInput, 3},
		{fmt.Errorf("%w: a bad option", ieee20305.ErrConfiguration), string(errs.KindInvalidInput), errs.CodeInvalidInput, 3},
		{errors.New("something else"), string(errs.KindInternal), errs.CodeInternalUnexpected, 10},
	} {
		r := replyError(tc.err)
		if r.Kind != tc.kind || r.Code != tc.code || r.Message != tc.err.Error() {
			t.Errorf("replyError(%v) = %+v, want %s/%s", tc.err, r, tc.kind, tc.code)
		}
		if got := errs.ExitCodeForKind(errs.Kind(r.Kind)); got != tc.exit {
			t.Errorf("%v: exit %d, want %d", tc.err, got, tc.exit)
		}
	}
}
