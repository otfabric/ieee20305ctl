// SPDX-License-Identifier: MIT

// Package server is the server side of ieee20305ctl: an IEEE 2030.5 server
// seeded from a file, and the operator commands that act on it while it
// runs, through its control socket.
package server

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	ieee20305 "github.com/otfabric/go-ieee20305"
	"github.com/otfabric/go-ieee20305/discovery"
	"github.com/otfabric/go-ieee20305/security"
	"github.com/otfabric/go-ieee20305/server"
	"github.com/otfabric/go-ieee20305/tlsccm"
	"github.com/spf13/cobra"

	"github.com/otfabric/ieee20305ctl/internal/conn"
	"github.com/otfabric/ieee20305ctl/internal/emit"
	"github.com/otfabric/ieee20305ctl/internal/errs"
	"github.com/otfabric/ieee20305ctl/internal/format"
	"github.com/otfabric/ieee20305ctl/internal/ieee"
	"github.com/otfabric/ieee20305ctl/internal/runner"
	"github.com/otfabric/ieee20305ctl/internal/site"
	"github.com/otfabric/ieee20305ctl/internal/types"
)

// NewCmd returns the server command group.
func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "server",
		Short: "Serve IEEE 2030.5 to devices, and operate the server while it runs",
		Long: `"server start" serves IEEE 2030.5 over HTTPS with mutual TLS, from a seed file: the
devices it knows with their PINs, and the DER programs, controls and tariffs it assigns
them (server generate-config writes an example). It writes a record per thing that
happens: devices registering, requests (with --log-requests), Responses, notifications,
event status changes.

With --control-socket, an operator acts on the running server: issue-control and cancel
change the controls devices receive, set-default their default control, provision and
register add devices, devices and get read what the server holds.`,
	}
	cmd.AddCommand(newStartCmd(), newGenerateConfigCmd(), newDevicesCmd(), newGetCmd(),
		newIssueControlCmd(), newCancelCmd(), newSetDefaultCmd(), newProvisionCmd(), newRegisterCmd())
	return cmd
}

type startConfig struct {
	Listen         string        `flag:"listen" env:"IEEE20305CTL_LISTEN" desc:"Address to listen on"`
	Cert           string        `flag:"cert" env:"IEEE20305CTL_SERVER_CERT" desc:"Server certificate (PEM)"`
	Key            string        `flag:"key" env:"IEEE20305CTL_SERVER_KEY" desc:"Private key of the server certificate (PEM)"`
	CA             string        `flag:"ca" env:"IEEE20305CTL_CA" desc:"CA certificates of the devices (PEM)"`
	Config         string        `flag:"config" env:"IEEE20305CTL_SERVER_CONFIG" desc:"Seed file (YAML or JSON): devices, programs, tariffs; see server generate-config"`
	CCM8           bool          `flag:"ccm8" desc:"Serve TLS_ECDHE_ECDSA_WITH_AES_128_CCM_8 first, then AES-128-GCM (for GridAPPS-D and EPRI clients)"`
	Profile        string        `flag:"profile" env:"IEEE20305CTL_PROFILE" desc:"Profile: ieee20305 or csipaus (CSIP-AUS documents, connection points, IEEE 2030.5-2018)"`
	Edition        string        `flag:"edition" env:"IEEE20305CTL_EDITION" desc:"Edition of devices the seed does not give one: 2023 or 2018"`
	InBand         bool          `flag:"in-band" desc:"Let unknown devices post their EndDevice (in-band registration)"`
	AssignedOnly   bool          `flag:"assigned-devices-only" desc:"Deprecated: aggregators register only the devices the seed assigns them (managed_by) by default; overrides --aggregator-first-claim"`
	FirstClaim     bool          `flag:"aggregator-first-claim" desc:"WARNING: lets any aggregator register, and from then on act for, any device the seed does not name, the first to post its LFDI taking it (CSIP-AUS open enrolment); neither the device nor another aggregator can take it back. Only for aggregators every party trusts"`
	ControlSocket  string        `flag:"control-socket" env:"IEEE20305CTL_CONTROL_SOCKET" desc:"Unix socket of the operator commands (none when empty)"`
	Duration       time.Duration `flag:"duration" desc:"Stop after this long (0: until interrupted)"`
	LogRequests    bool          `flag:"log-requests" desc:"Write a record for every request"`
	NotifyLoopback bool          `flag:"notify-loopback" desc:"Deliver notifications to loopback and link-local addresses too (for local tests)"`
	Advertise      bool          `flag:"advertise" desc:"Advertise the server with DNS-SD (_smartenergy._tcp) on the local network"`
	MaxConns       int           `flag:"max-connections" desc:"Most connections open at once, TLS handshakes included; more wait until one closes (0: no limit)"`
	Format         string        `flag:"format" env:"IEEE20305CTL_FORMAT" desc:"Output format: text, json or table"`
}

func newStartCmd() *cobra.Command {
	c := startConfig{Listen: "0.0.0.0:8443", Profile: "ieee20305", Edition: "2023", Format: "text", MaxConns: defaultServerConns}
	cmd := &cobra.Command{
		Use:   "start",
		Short: "Serve IEEE 2030.5 to devices",
		Long: `Serve IEEE 2030.5 over HTTPS with mutual TLS on --listen, seeded from --config, until
interrupted or --duration. The server presents --cert, and accepts devices whose
certificates --ca verifies. Its DeviceCapability is at /dcap.

Records: listening; device_provisioned per device of the seed; control_issued per
control; then log (registrations, subscriptions), response, notification, event_status
and, with --log-requests, request. Records that standard output does not keep up with
are dropped and counted (events_dropped); changes of event status the server did not
record are counted too (event_transitions_dropped). With --format json the records are
JSON Lines.`,
		Example: `  ieee20305ctl server start --cert server.pem --key server.key --ca ca.pem --config seed.yaml
  ieee20305ctl server start --cert server.pem --key server.key --ca ca.pem --config seed.yaml \
      --control-socket /tmp/ieee20305.sock --format json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runner.RunStream(cmd, c.Format, c.validate, func(ctx context.Context, out *format.StreamWriter) (int, error) {
				return c.run(ctx, out, cmd.ErrOrStderr())
			})
		},
	}
	runner.RegisterCommandCfg(cmd, &c)
	return cmd
}

func (c *startConfig) validate() error {
	if c.Cert == "" || c.Key == "" || c.CA == "" {
		return errs.InvalidInput(errs.CodeInvalidInput, "--cert, --key and --ca are required: IEEE 2030.5 is mutual TLS", nil)
	}
	if _, _, err := net.SplitHostPort(c.Listen); err != nil {
		return errs.InvalidInput(errs.CodeInvalidInput, fmt.Sprintf("--listen %q: host:port", c.Listen), err)
	}
	switch c.Profile {
	case "ieee20305", "csipaus":
	default:
		return errs.InvalidInput(errs.CodeInvalidInput, fmt.Sprintf("--profile %q: ieee20305 or csipaus", c.Profile), nil)
	}
	if _, err := ieee20305.ParseEdition(c.Edition); err != nil {
		return errs.InvalidInput(errs.CodeInvalidInput, fmt.Sprintf("--edition %q: 2023 or 2018", c.Edition), err)
	}
	if c.MaxConns < 0 {
		return errs.InvalidInput(errs.CodeInvalidInput, "--max-connections must not be negative (0: no limit)", nil)
	}
	return nil
}

// The limits of the HTTP server of server start. A request of a device and
// its answer are small documents (the go-ieee20305 server bounds bodies
// itself): a peer that stalls a request, does not read its answer, or
// keeps a connection idle is cut off.
var (
	readTimeout    = 30 * time.Second // a request, its body included
	writeTimeout   = 30 * time.Second // from the end of the request's headers to the end of the answer
	idleTimeout    = 2 * time.Minute  // a keep-alive connection between requests
	maxHeaderBytes = 64 << 10         // the headers of a request
)

// defaultServerConns is the default of --max-connections: the connections
// open at once, TLS handshakes included, beyond which more wait.
const defaultServerConns = 256

// newHTTPServer is the HTTP server of server start, serving h.
func newHTTPServer(h http.Handler) *http.Server {
	return &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: readTimeout, WriteTimeout: writeTimeout,
		IdleTimeout: idleTimeout, MaxHeaderBytes: maxHeaderBytes, ErrorLog: log.New(io.Discard, "", 0)}
}

// The bounds of the stop of server start: the requests in progress, then
// the server's background work; emit.DrainTimeout bounds the records still
// queued. statsInterval is how often the counters of the server are looked
// at. Variables for the tests.
var (
	drainTimeout  = 5 * time.Second
	closeTimeout  = 5 * time.Second
	statsInterval = time.Second
)

// run serves until ctx ends. Its records go through an emit.Writer: no
// goroutine of the server waits for out. When it stops it waits for the
// requests in progress, then for the server, each at most its bound, and
// reports what it abandons; the records out did not take are counted on
// stderr.
func (c *startConfig) run(ctx context.Context, out *format.StreamWriter, stderr io.Writer) (code int, err error) {
	cert, err := conn.LoadKeyPair(c.Cert, c.Key)
	if err != nil {
		return 0, err
	}
	roots, err := conn.LoadPool(c.CA)
	if err != nil {
		return 0, err
	}
	var seed *site.Seed
	if c.Config != "" {
		if seed, err = site.LoadSeed(c.Config); err != nil {
			return 0, errs.InvalidInput(errs.CodeInvalidConfig, err.Error(), err)
		}
	}
	if c.Duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Duration)
		defer cancel()
	}
	w := emit.New(out)
	record := w.Write
	var stop stopping
	defer func() {
		stop.run(record)
		n, werr := w.Close()
		if n > 0 {
			_, _ = fmt.Fprintf(stderr, "ieee20305ctl: %d records not written: the output did not keep up\n", n)
		}
		if err == nil && werr != nil {
			code, err = 0, errs.Output(errs.CodeOutputWriteFailed, werr)
		}
	}()
	edition, _ := ieee20305.ParseEdition(c.Edition)
	inner, err := net.Listen("tcp", c.Listen)
	if err != nil {
		return 0, errs.New(errs.KindTransport, errs.CodeListenFailed, fmt.Sprintf("listen on %s: %v", c.Listen, err), err)
	}
	addr := inner.Addr().String()
	record(&types.Event{Time: time.Now().UTC(), Kind: "listening", Address: addr,
		Message: fmt.Sprintf("https://%s/dcap (%s, %s)", addr, c.Profile, edition)})
	s, err := site.New(ctx, site.Options{Profile: c.Profile, Edition: edition, InBand: c.InBand, AggregatorFirstClaim: c.FirstClaim && !c.AssignedOnly, ServerCert: cert,
		DeviceCAs: roots, CCM8: c.CCM8, NotifyLoopback: c.NotifyLoopback, LogRequests: c.LogRequests, Events: record}, seed)
	if err != nil {
		_ = inner.Close()
		return 0, errs.InvalidInput(errs.CodeInvalidConfig, "the seed: "+err.Error(), err)
	}
	stop.server = siteServer{s}
	stop.watchStats(ctx, record)
	if c.ControlSocket != "" {
		if err := s.ServeControl(ctx, c.ControlSocket); err != nil {
			_ = inner.Close()
			return 0, errs.New(errs.KindTransport, errs.CodeControlSocketFailed, fmt.Sprintf("the control socket %s: %v", c.ControlSocket, err), err)
		}
		record(&types.Event{Time: time.Now().UTC(), Kind: "control_socket", Address: c.ControlSocket})
	}
	hs := newHTTPServer(s.Server)
	l, err := newServerListener(inner, c.MaxConns, c.CCM8, cert, roots, hs)
	if err != nil {
		_ = inner.Close()
		return 0, errs.InvalidInput(errs.CodeInvalidCertificate, err.Error(), err)
	}
	go func() { _ = hs.Serve(l) }()
	stop.hs = hs
	if c.Advertise {
		port, _ := strconv.Atoi(addr[strings.LastIndex(addr, ":")+1:])
		host, _ := os.Hostname()
		adv, err := advertise(ctx, discovery.Service{Instance: "ieee20305ctl " + host, Port: port,
			TXT: map[string]string{discovery.KeyTXTVersion: "1", discovery.KeyDcap: "/dcap", discovery.KeyHTTPS: strconv.Itoa(port)}},
			discovery.AdvertiseOptions{})
		if err != nil {
			record(&types.Event{Time: time.Now().UTC(), Kind: "warning", Message: "DNS-SD advertisement: " + err.Error()})
		} else {
			stop.adv = adv
			record(&types.Event{Time: time.Now().UTC(), Kind: "advertised", Message: discovery.ServiceType + " port " + strconv.Itoa(port)})
		}
	}
	<-ctx.Done()
	return errs.ExitOK, nil
}

// advertise is discovery.Advertise; a test replaces it.
var advertise = func(ctx context.Context, s discovery.Service, o discovery.AdvertiseOptions) (interface{ Close() error }, error) {
	return discovery.Advertise(ctx, s, o)
}

// stopping is what server start stops when it returns, in this order: the
// HTTP server (the requests in progress end, at most drainTimeout), the
// DNS-SD advertisement, the counters of the server, the server (its
// background work, at most closeTimeout).
type stopping struct {
	hs        *http.Server
	adv       interface{ Close() error }
	server    stoppable
	stats     func() // stops watchStats and waits for it
	reported  uint64 // the dropped event transitions reported
	statsLock sync.Mutex
}

// stoppable is the server of a site, as stopping sees it.
type stoppable interface {
	Close() error
	AbandonedCallbacks() int
	Stats() server.Stats
}

// siteServer is the stoppable of a site.
type siteServer struct{ *site.Site }

func (s siteServer) AbandonedCallbacks() int { return s.Server.AbandonedCallbacks() }
func (s siteServer) Stats() server.Stats     { return s.Server.Stats() }

func (s *stopping) run(record func(*types.Event)) {
	if s.hs != nil {
		ctx, cancel := context.WithTimeout(context.Background(), drainTimeout)
		err := s.hs.Shutdown(ctx)
		cancel()
		if err != nil {
			_ = s.hs.Close()
			record(warning(fmt.Sprintf("stopping: the requests in progress did not end within %s; their connections were closed", drainTimeout)))
		}
	}
	if s.adv != nil {
		_ = s.adv.Close()
	}
	if s.server == nil {
		return
	}
	if s.stats != nil {
		s.stats()
	}
	done := make(chan struct{})
	go func() {
		_ = s.server.Close()
		close(done)
	}()
	t := time.NewTimer(closeTimeout)
	defer t.Stop()
	select {
	case <-done:
		if n := s.server.AbandonedCallbacks(); n > 0 {
			record(warning(fmt.Sprintf("stopping: %d callbacks of the server were still running and are abandoned", n)))
		}
	case <-t.C:
		record(warning(fmt.Sprintf("stopping: the server did not stop within %s; its background work is abandoned", closeTimeout)))
	}
	s.reportStats(record)
}

// watchStats reports the event transitions the server did not tell
// (Stats.DroppedEventTransitions) every statsInterval, until ctx ends or
// the server stops.
func (s *stopping) watchStats(ctx context.Context, record func(*types.Event)) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	s.stats = func() {
		cancel()
		<-done
	}
	go func() {
		defer close(done)
		t := time.NewTicker(statsInterval)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				s.reportStats(record)
			case <-ctx.Done():
				return
			}
		}
	}()
}

// reportStats writes an event_transitions_dropped record when the server
// dropped event transitions since the last one.
func (s *stopping) reportStats(record func(*types.Event)) {
	s.statsLock.Lock()
	defer s.statsLock.Unlock()
	n := s.server.Stats().DroppedEventTransitions
	if n <= s.reported {
		return
	}
	record(&types.Event{Time: time.Now().UTC(), Kind: "event_transitions_dropped", Dropped: int64(n - s.reported), //nolint:gosec // a count
		Message: fmt.Sprintf("%d changes of event status not reported: the server's event writer did not keep up", n-s.reported)})
	s.reported = n
}

func warning(msg string) *types.Event {
	return &types.Event{Time: time.Now().UTC(), Kind: "warning", Message: msg}
}

// serverListener is the TLS listener of server start on inner, at most
// maxConns connections of which are open at once (0: no limit). The limit
// is on the TCP connections, before TLS: a connection that waits for a
// slot has not started its handshake.
//
// With ccm8 the handshakes are those of tlsccm, which hs is configured
// for. tlsccm holds at most 1024 connections in their handshake or waiting
// for Accept, at most 64 of them from one source (an IPv4 address or an
// IPv6 /64): a connection beyond that share is closed as soon as it is
// accepted, where without ccm8 it would wait for a slot like any other.
// Close of the listener closes inner, which ends an Accept that waits for
// a slot, so that tlsccm's Close does not wait for it.
// newServerListener is serverListener; a test replaces it to fail.
var newServerListener = serverListener

func serverListener(inner net.Listener, maxConns int, ccm8 bool, cert tls.Certificate, roots *x509.CertPool, hs *http.Server) (net.Listener, error) {
	limited := conn.LimitListener(inner, maxConns)
	if !ccm8 {
		return tls.NewListener(limited, security.ServerTLSConfig(cert, roots)), nil
	}
	l, err := tlsccm.NewListener(limited, cert, roots, tlsccm.Options{AllowGCM: true})
	if err != nil {
		return nil, err
	}
	tlsccm.ConfigureServer(hs)
	return l, nil
}

type generateConfig struct {
	Output string `flag:"output" desc:"Write to this file instead of stdout"`
	Force  bool   `flag:"force" desc:"Overwrite --output"`
}

func newGenerateConfigCmd() *cobra.Command {
	c := generateConfig{}
	cmd := &cobra.Command{
		Use:     "generate-config",
		Short:   "Write an example seed file, commented",
		Example: `  ieee20305ctl server generate-config --output seed.yaml`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if c.Output == "" {
				_, err := io.WriteString(cmd.OutOrStdout(), site.Example)
				return err
			}
			if _, err := os.Stat(c.Output); err == nil && !c.Force {
				return errs.InvalidInput(errs.CodeOutputFileCreateFailed, c.Output+" exists; use --force to overwrite", nil)
			}
			if err := os.WriteFile(filepath.Clean(c.Output), []byte(site.Example), 0o600); err != nil {
				return errs.Output(errs.CodeOutputFileWriteFailed, err)
			}
			_, err := fmt.Fprintf(cmd.ErrOrStderr(), "wrote %s\n", c.Output)
			return err
		},
	}
	runner.RegisterCommandCfg(cmd, &c)
	return cmd
}

// ControlConfig are the flags of the operator commands.
type ControlConfig struct {
	Socket  string        `flag:"control-socket" env:"IEEE20305CTL_CONTROL_SOCKET" desc:"Unix socket of the running server start"`
	Timeout time.Duration `flag:"timeout" desc:"Time limit of the operation"`
	Format  string        `flag:"format" env:"IEEE20305CTL_FORMAT" desc:"Output format: text, json or table"`
}

func newControl() ControlConfig { return ControlConfig{Timeout: 30 * time.Second, Format: "text"} }

func (c *ControlConfig) validate() error {
	if c.Socket == "" {
		return errs.InvalidInput(errs.CodeInvalidInput, "--control-socket is required (or IEEE20305CTL_CONTROL_SOCKET)", nil)
	}
	return nil
}

// call runs one operation on the control socket and writes its result.
func call(cmd *cobra.Command, c *ControlConfig, validate func() error, req func() (site.Request, any, error)) error {
	return runner.RunFormattedChecked(cmd, c.Format, func() error {
		if err := c.validate(); err != nil {
			return err
		}
		if validate != nil {
			return validate()
		}
		return nil
	}, func(ctx context.Context) (any, error) {
		r, result, err := req()
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(ctx, c.Timeout)
		defer cancel()
		if err := site.Call(ctx, c.Socket, r, result); err != nil {
			return nil, err
		}
		return result, nil
	})
}

// Devices is the result of server devices.
type Devices struct {
	Devices []site.DeviceInfo `json:"devices"`
}

func (d *Devices) MarshalTextOutput() (string, error) {
	if len(d.Devices) == 0 {
		return "no devices", nil
	}
	var b strings.Builder
	for _, x := range d.Devices {
		state := "not registered"
		if x.Registered {
			state = fmt.Sprintf("registered, PIN %d", x.PIN)
		}
		fmt.Fprintf(&b, "%s  LFDI %s  SFDI %s  %s\n", format.Display(x.EndDevice), format.Display(x.LFDI), format.Display(x.SFDI), state)
	}
	return b.String(), nil
}

func (d *Devices) TableHeaders() []string {
	return []string{"END_DEVICE", "LFDI", "SFDI", "REGISTERED", "PIN"}
}
func (d *Devices) TableRows() [][]string {
	rows := [][]string{}
	for _, x := range d.Devices {
		rows = append(rows, []string{x.EndDevice, x.LFDI, x.SFDI, strconv.FormatBool(x.Registered), strconv.FormatUint(uint64(x.PIN), 10)})
	}
	return rows
}

func newDevicesCmd() *cobra.Command {
	c := newControl()
	cmd := &cobra.Command{
		Use:   "devices",
		Short: "List the devices of the running server",
		Args:  cobra.NoArgs,
	}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		var list []site.DeviceInfo
		return runner.RunFormattedChecked(cmd, c.Format, c.validate, func(ctx context.Context) (any, error) {
			ctx, cancel := context.WithTimeout(ctx, c.Timeout)
			defer cancel()
			if err := site.Call(ctx, c.Socket, site.Request{Op: "devices"}, &list); err != nil {
				return nil, err
			}
			if list == nil {
				list = []site.DeviceInfo{}
			}
			return &Devices{Devices: list}, nil
		})
	}
	runner.RegisterCommandCfg(cmd, &c)
	return cmd
}

// Element is the result of server get.
type Element struct{ site.Element }

func (e *Element) MarshalTextOutput() (string, error) { return e.XML, nil }

func newGetCmd() *cobra.Command {
	c := newControl()
	cmd := &cobra.Command{
		Use:     "get <href>",
		Short:   "Read a resource of the running server, as the server holds it",
		Example: `  ieee20305ctl server get /edev/1/rsps --control-socket /tmp/ieee20305.sock`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return call(cmd, &c, nil, func() (site.Request, any, error) {
				return site.Request{Op: "get", Href: args[0]}, &Element{}, nil
			})
		},
	}
	runner.RegisterCommandCfg(cmd, &c)
	return cmd
}

func confirmed(yes bool, what string) error {
	if !yes {
		return errs.New(errs.KindUsage, errs.CodeConfirmationRequired, what+" changes what devices receive: confirm with --yes", nil)
	}
	return nil
}

type issueConfig struct {
	ControlConfig
	Program     string        `flag:"program" desc:"Program: its href or description (default: the only one)"`
	Description string        `flag:"description" desc:"Description of the control"`
	Set         []string      `flag:"set" desc:"Controls as name=value: opModConnect=false, opModMaxLimW=50 (percent), opModExpLimW=1500 (W), ..."`
	Start       time.Duration `flag:"start" desc:"Start, from now"`
	Duration    time.Duration `flag:"duration" desc:"Length of the control"`
	NoResponses bool          `flag:"no-responses" desc:"Ask for no Responses"`
	Yes         bool          `flag:"yes" desc:"Confirm: devices act on the control"`
}

func newIssueControlCmd() *cobra.Command {
	c := issueConfig{ControlConfig: newControl(), Duration: time.Hour}
	cmd := &cobra.Command{
		Use:   "issue-control",
		Short: "Issue a DER control to a program of the running server",
		Long: `Create a DER control in a program: the devices of the program receive it at their next
poll (or notification), schedule it, and answer it with Responses. Settings by schema name:
` + strings.Join(ieee.Names(), ", ") + `.`,
		Example: `  ieee20305ctl server issue-control --program "Utility program" --set opModMaxLimW=30 --duration 30m --yes
  ieee20305ctl server issue-control --set opModExpLimW=1500 --start 5m --duration 1h --yes`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return call(cmd, &c.ControlConfig, func() error {
				if err := confirmed(c.Yes, "issue-control"); err != nil {
					return err
				}
				if len(c.Set) == 0 {
					return errs.InvalidInput(errs.CodeInvalidInput, "--set at least one control", nil)
				}
				if _, err := ieee.ParseSettings(c.Set); err != nil {
					return errs.InvalidInput(errs.CodeInvalidInput, err.Error(), err)
				}
				if c.Duration <= 0 || c.Start < 0 {
					return errs.InvalidInput(errs.CodeInvalidInput, "--duration must be positive, and --start not negative", nil)
				}
				return nil
			}, func() (site.Request, any, error) {
				ctl := &site.ControlRequest{Program: c.Program, Description: c.Description, Set: c.Set,
					StartAt: time.Now().Add(c.Start), Duration: c.Duration, NoResponses: c.NoResponses}
				return site.Request{Op: "issue-control", Control: ctl}, &site.Created{Action: "issued"}, nil
			})
		},
	}
	runner.RegisterCommandCfg(cmd, &c)
	return cmd
}

type cancelConfig struct {
	ControlConfig
	Yes bool `flag:"yes" desc:"Confirm: devices stop the control"`
}

func newCancelCmd() *cobra.Command {
	c := cancelConfig{ControlConfig: newControl()}
	cmd := &cobra.Command{
		Use:     "cancel <control-href>",
		Short:   "Cancel a DER control of the running server",
		Example: `  ieee20305ctl server cancel /derp/1/derc/2 --yes`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return call(cmd, &c.ControlConfig, func() error { return confirmed(c.Yes, "cancel") }, func() (site.Request, any, error) {
				return site.Request{Op: "cancel", Href: args[0]}, &site.Created{Action: "cancelled"}, nil
			})
		},
	}
	runner.RegisterCommandCfg(cmd, &c)
	return cmd
}

type setDefaultConfig struct {
	ControlConfig
	Program string   `flag:"program" desc:"Program: its href or description (default: the only one)"`
	Set     []string `flag:"set" desc:"Controls as name=value, as issue-control takes them"`
	Yes     bool     `flag:"yes" desc:"Confirm: devices apply it when no control does"`
}

func newSetDefaultCmd() *cobra.Command {
	c := setDefaultConfig{ControlConfig: newControl()}
	cmd := &cobra.Command{
		Use:     "set-default",
		Short:   "Set the default control of a program of the running server",
		Example: `  ieee20305ctl server set-default --program "Utility program" --set opModConnect=true --set opModMaxLimW=80 --yes`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return call(cmd, &c.ControlConfig, func() error {
				if err := confirmed(c.Yes, "set-default"); err != nil {
					return err
				}
				if _, err := ieee.ParseSettings(c.Set); err != nil {
					return errs.InvalidInput(errs.CodeInvalidInput, err.Error(), err)
				}
				return nil
			}, func() (site.Request, any, error) {
				return site.Request{Op: "set-default", Program: c.Program, Set: c.Set}, &site.Created{Action: "default set"}, nil
			})
		},
	}
	runner.RegisterCommandCfg(cmd, &c)
	return cmd
}

type provisionConfig struct {
	ControlConfig
	Cert         string `flag:"cert" desc:"Certificate of the device (PEM)"`
	LFDI         string `flag:"lfdi" desc:"LFDI of the device, instead of --cert"`
	PIN          uint32 `flag:"pin" desc:"Registration PIN"`
	Edition      string `flag:"edition" desc:"Edition of the device: 2023 or 2018 (default: the server's)"`
	Role         string `flag:"role" desc:"device, aggregator or operator"`
	Unregistered bool   `flag:"unregistered" desc:"Leave the device unregistered (server register later)"`
}

func newProvisionCmd() *cobra.Command {
	c := provisionConfig{ControlConfig: newControl(), Role: "device"}
	cmd := &cobra.Command{
		Use:   "provision",
		Short: "Tell the running server of a device",
		Long: `Provision a device on the running server: its EndDevice, its Registration with --pin, and
for a device the programs and tariffs of the seed.`,
		Example: `  ieee20305ctl server provision --cert device-2.pem --pin 222226`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return call(cmd, &c.ControlConfig, func() error {
				if (c.Cert == "") == (c.LFDI == "") {
					return errs.InvalidInput(errs.CodeInvalidFlagCombination, "give --cert or --lfdi", nil)
				}
				return nil
			}, func() (site.Request, any, error) {
				d := &site.DeviceSeed{LFDI: c.LFDI, PIN: c.PIN, Edition: c.Edition, Role: c.Role, Unregistered: c.Unregistered}
				if c.Cert != "" {
					cert, err := conn.LoadCertificate(c.Cert)
					if err != nil {
						return site.Request{}, nil, err
					}
					d.LFDI = security.CertificateLFDI(cert).String()
				}
				return site.Request{Op: "provision", Device: d}, &site.Created{Action: "provisioned"}, nil
			})
		},
	}
	runner.RegisterCommandCfg(cmd, &c)
	return cmd
}

type registerConfig struct {
	ControlConfig
	LFDI string `flag:"lfdi" desc:"LFDI of the device"`
	PIN  uint32 `flag:"pin" desc:"Registration PIN"`
}

func newRegisterCmd() *cobra.Command {
	c := registerConfig{ControlConfig: newControl()}
	cmd := &cobra.Command{
		Use:     "register",
		Short:   "Register a device the running server knows (in-band or unregistered)",
		Example: `  ieee20305ctl server register --lfdi 3E4F45AB31EDFE5B67E343E5E4562E31984E23E5 --pin 111115`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return call(cmd, &c.ControlConfig, func() error {
				if _, err := security.ParseLFDI(c.LFDI); err != nil {
					return errs.InvalidInput(errs.CodeInvalidInput, "--lfdi: "+err.Error(), err)
				}
				return nil
			}, func() (site.Request, any, error) {
				return site.Request{Op: "register", LFDI: c.LFDI, PIN: c.PIN}, &site.Created{Action: "registered"}, nil
			})
		},
	}
	runner.RegisterCommandCfg(cmd, &c)
	return cmd
}
