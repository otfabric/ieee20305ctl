// SPDX-License-Identifier: MIT

package server

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/otfabric/go-ieee20305/tlsccm"
)

// serverPKI is a self-signed ECDSA P-256 certificate, the server's, whose
// pool stands for the devices' CAs.
func serverPKI(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "server"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, IsCA: true, BasicConstraintsValid: true,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(c)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: c}, pool
}

// stalled opens n connections to addr that send nothing, as a peer that
// never starts its handshake.
func stalled(t *testing.T, addr string, n int) []net.Conn {
	t.Helper()
	cs := make([]net.Conn, 0, n)
	for range n {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		cs = append(cs, c)
	}
	return cs
}

// The listener of server start --ccm8 is tlsccm's over the connection
// limit of --max-connections. With the only slot held by a connection the
// server serves, and another peer waiting for a slot, Close returns at
// once with no error and leaves no goroutine in the limit listener: its
// Close ends the Accept that waits for a slot, as tlsccm v0.6.0 relies on
// (it gives up on an inner listener that does not after a second, with
// ErrTimeout, and counts what it left in AbandonedCallbacks).
func TestCCM8ListenerCloseWithEverySlotHeld(t *testing.T) {
	cert, roots := serverPKI(t)
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l, err := serverListener(inner, 1, true, cert, roots, newHTTPServer(nil))
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan net.Conn, 1)
	go func() {
		if c, err := l.Accept(); err == nil {
			served <- c
		}
	}()
	// The device's handshake, with AES-128-GCM, which the server offers
	// after CCM_8.
	dc, err := tls.Dial("tcp", inner.Addr().String(), &tls.Config{Certificates: []tls.Certificate{cert}, RootCAs: roots,
		ServerName: "server", InsecureSkipVerify: true, MaxVersion: tls.VersionTLS12}) //nolint:gosec // a test of the listener, not of verification
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dc.Close() })
	var sc net.Conn
	select {
	case sc = <-served: // it holds the slot until the end of the test
		t.Cleanup(func() { _ = sc.Close() })
	case <-time.After(5 * time.Second):
		t.Fatal("the device was not accepted")
	}
	stalled(t, inner.Addr().String(), 1) // it waits for the slot
	time.Sleep(100 * time.Millisecond)

	start := time.Now()
	if err := l.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Errorf("Close took %v: it waited for the limit listener", d)
	}
	if n := tlsccm.AbandonedCallbacks(l); n != 0 {
		t.Errorf("AbandonedCallbacks after Close = %d, want 0", n)
	}
	if _, err := l.Accept(); !errors.Is(err, net.ErrClosed) {
		t.Errorf("Accept after Close: %v, want net.ErrClosed", err)
	}
	if err := l.Close(); !errors.Is(err, net.ErrClosed) {
		t.Errorf("a second Close: %v, want net.ErrClosed", err)
	}
}

// With --ccm8, the connections of one source in their handshake have a
// share of 64 (tlsccm v0.5.0): of 70 peers of one address that send
// nothing, within the default --max-connections of 256, 64 are held in
// their handshake and 6 are closed at once.
func TestCCM8ListenerShareOfASource(t *testing.T) {
	cert, roots := serverPKI(t)
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l, err := serverListener(inner, defaultServerConns, true, cert, roots, newHTTPServer(nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	const peers, share = 70, 64
	cs := stalled(t, inner.Addr().String(), peers)
	var mu sync.Mutex
	closed := 0
	var wg sync.WaitGroup
	for _, c := range cs {
		wg.Go(func() {
			// A held peer's handshake times out after 10 s; 3 s tells the
			// two apart.
			_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
			_, err := c.Read(make([]byte, 1))
			var ne net.Error
			if !errors.As(err, &ne) || !ne.Timeout() {
				mu.Lock()
				closed++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if closed != peers-share {
		t.Errorf("%d of %d peers of one source were closed at once, want %d", closed, peers, peers-share)
	}
}

// Without --ccm8 the listener is crypto/tls over the same limit, and its
// configuration is that of package security.
func TestListenerWithoutCCM8(t *testing.T) {
	cert, roots := serverPKI(t)
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	hs := newHTTPServer(nil)
	l, err := serverListener(inner, 0, false, cert, roots, hs)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if l.Addr().String() != inner.Addr().String() {
		t.Errorf("address %s, want %s", l.Addr(), inner.Addr())
	}
	if hs.ConnContext != nil {
		t.Error("the HTTP server was configured for tlsccm")
	}
	if tlsccm.AbandonedCallbacks(l) != 0 {
		t.Error("AbandonedCallbacks of a crypto/tls listener")
	}
}

// tlsccm's refusal of its certificates is an error of serverListener,
// before anything is accepted; with --ccm8 the HTTP server is configured
// for tlsccm's connections.
func TestCCM8ListenerConfiguration(t *testing.T) {
	cert, _ := serverPKI(t)
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = inner.Close() }()
	if _, err := serverListener(inner, 0, true, cert, nil, newHTTPServer(nil)); err == nil {
		t.Error("serverListener took no device CAs")
	}
	hs := newHTTPServer(nil)
	l, err := serverListener(inner, 0, true, cert, x509.NewCertPool(), hs)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if hs.ConnContext == nil {
		t.Error("the HTTP server was not configured for tlsccm")
	}
}
