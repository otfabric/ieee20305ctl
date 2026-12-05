// SPDX-License-Identifier: MIT

package client

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	ieee20305 "github.com/otfabric/go-ieee20305"
	"github.com/otfabric/go-ieee20305/agent"
	"github.com/otfabric/go-ieee20305/schedule"
	"github.com/spf13/cobra"

	"github.com/otfabric/ieee20305ctl/internal/conn"
	"github.com/otfabric/ieee20305ctl/internal/emit"
	"github.com/otfabric/ieee20305ctl/internal/errs"
	"github.com/otfabric/ieee20305ctl/internal/format"
	"github.com/otfabric/ieee20305ctl/internal/ieee"
	"github.com/otfabric/ieee20305ctl/internal/runner"
	"github.com/otfabric/ieee20305ctl/internal/types"
)

type runConfig struct {
	Common
	PIN        uint32        `flag:"pin" env:"IEEE20305CTL_PIN" desc:"PIN the device was given out of band; the agent stops when the Registration has another (0: do not check)"`
	PollRate   time.Duration `flag:"poll-rate" desc:"Poll at this rate instead of the server's pollRate"`
	Duration   time.Duration `flag:"duration" desc:"Stop after this long (0: until interrupted)"`
	Power      int64         `flag:"report-power" desc:"Report this real power (W) through a metering mirror at --post-rate (0: no metering)"`
	PostRate   time.Duration `flag:"post-rate" desc:"Rate of the metering reports of --report-power"`
	Listen     string        `flag:"notify-listen" desc:"Serve a notification listener on this address and subscribe to the device's programs (needs --notify-url when the address is not reachable as is)"`
	NotifyURL  string        `flag:"notify-url" desc:"URL the server posts notifications to"`
	Anonymous  bool          `flag:"notify-allow-anonymous" desc:"Also take notifications from a peer that presents no certificate, as some servers (GridAPPS-D) post them; anyone who reaches the listener can then post notifications"`
	MaxConns   int           `flag:"notify-max-connections" desc:"Most connections to the notification listener open at once, TLS handshakes included; more wait until one closes (0: no limit)"`
	Subscribed time.Duration `flag:"subscribed-poll-rate" desc:"Poll rate while subscribed"`
	Polls      bool          `flag:"polls" desc:"Write a record for each poll too, not only for failed ones"`
}

func newRunCmd() *cobra.Command {
	c := runConfig{Common: newCommon(), PostRate: time.Minute, Subscribed: 15 * time.Minute, MaxConns: defaultListenerConns}
	cmd := &cobra.Command{
		Use:   "run",
		Short: "Run a device agent: register, poll, schedule events and answer them",
		Long: `Run the device agent of go-ieee20305 as the device: it registers (checking --pin), polls
its FunctionSetAssignments at the server's pollRate, schedules the events of its DER,
demand response, pricing, messaging, prepayment and flow reservation programs with
primacy and randomization, and posts the Responses they ask for. With --report-power it
mirrors its metering; with --notify-listen it subscribes to its programs and polls less.

One record per thing that happens: started, a DER control (or other event) that is
Scheduled, Active, Completed, Cancelled or Superseded, with the controls it sets; the
default control; each Response posted; failed polls. With --format json the records are
JSON Lines. It stops when interrupted, after --duration, or on an error that waiting does
not fix (a refused certificate, a PIN that does not match), with that error's exit code.`,
		Example: `  ieee20305ctl client run --pin 111115
  ieee20305ctl client run --pin 111115 --report-power 4200 --duration 1h --format json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runner.RunStream(cmd, c.Format, func() error {
				if err := c.Validate(); err != nil {
					return err
				}
				if c.Listen != "" && c.NotifyURL == "" && strings.HasPrefix(c.Listen, "0.0.0.0") {
					return errs.InvalidInput(errs.CodeInvalidFlagCombination, "--notify-listen on 0.0.0.0 needs --notify-url, the URL the server reaches", nil)
				}
				if c.MaxConns < 0 {
					return errs.InvalidInput(errs.CodeInvalidInput, "--notify-max-connections must not be negative (0: no limit)", nil)
				}
				return nil
			}, func(ctx context.Context, out *format.StreamWriter) (int, error) {
				return c.run(ctx, out, cmd.ErrOrStderr())
			})
		},
	}
	runner.RegisterCommandCfg(cmd, &c)
	return cmd
}

// agentMetrics turns what the agent reports into records.
type agentMetrics struct {
	w     *emit.Writer
	polls bool
}

func (m agentMetrics) OnPoll(d time.Duration, err error) {
	switch {
	case err != nil:
		m.w.Write(&types.Event{Time: now(), Kind: "poll_failed", Message: err.Error()})
	case m.polls:
		m.w.Write(&types.Event{Time: now(), Kind: "poll", Message: d.Round(time.Millisecond).String()})
	}
}

func (m agentMetrics) OnEvent(agent.FunctionSet, schedule.Transition) {}

// agentLog turns the agent's report of a failed start, which it retries,
// into a start_failed record: before the agent has started, polls report
// nothing. The rest of the agent's log is not written.
type agentLog struct{ w *emit.Writer }

func (agentLog) Debugf(string, ...any) {}
func (agentLog) Infof(string, ...any)  {}
func (l agentLog) Warnf(format string, args ...any) {
	if strings.HasPrefix(format, "start failed") {
		l.w.Write(&types.Event{Time: now(), Kind: "start_failed", Message: fmt.Sprintf(format, args...)})
	}
}
func (l agentLog) Errorf(format string, args ...any) {
	if strings.HasPrefix(format, "cannot start") {
		l.w.Write(&types.Event{Time: now(), Kind: "start_failed", Message: fmt.Sprintf(format, args...)})
	}
}

func (m agentMetrics) OnResponse(fs agent.FunctionSet, status uint8, err error) {
	e := &types.Event{Time: now(), Kind: "response", Code: int(status), Status: statusName(status), Resource: fs.String()}
	if err != nil {
		e.Kind, e.Message = "response_failed", err.Error()
	}
	m.w.Write(e)
}

var functionSetEvents = map[agent.FunctionSet]string{
	agent.DER: "der_control", agent.DRLC: "load_control", agent.Messaging: "message", agent.Pricing: "price",
	agent.Prepayment: "supply_override", agent.FlowReservation: "flow_reservation",
}

// closeTimeout bounds the wait for the agent when client run stops. A
// variable for the tests.
var closeTimeout = 5 * time.Second

// run runs the agent until ctx ends or it fails. Its records go through an
// emit.Writer: no goroutine of the agent waits for out. When it stops it
// stops the notification listener, then the agent, at most closeTimeout,
// and reports what it abandons; the records out did not take are counted
// on stderr.
func (c *runConfig) run(ctx context.Context, out *format.StreamWriter, stderr io.Writer) (code int, err error) {
	d, err := c.Connect()
	if err != nil {
		return 0, err
	}
	if c.Duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Duration)
		defer cancel()
	}
	w := emit.New(out)
	var a *agent.Agent
	var stopListener func()
	defer func() {
		if stopListener != nil {
			stopListener()
		}
		if a != nil {
			closeAgent(a, w)
		}
		n, werr := w.Close()
		if n > 0 {
			_, _ = fmt.Fprintf(stderr, "ieee20305ctl: %d records not written: the output did not keep up\n", n)
		}
		if err == nil && werr != nil {
			code, err = 0, errs.Output(errs.CodeOutputWriteFailed, werr)
		}
	}()
	var started sync.Once
	transition := func(fs agent.FunctionSet) func(context.Context, schedule.Transition) error {
		return func(_ context.Context, t schedule.Transition) error {
			// Within the years JSON can write: a server's event of year 10000
			// would otherwise stop the stream (json_encode_failed).
			start, end := unix(ieee20305.TimeType(t.Event.Start.Unix())), unix(ieee20305.TimeType(t.Event.Start.Add(t.Event.Duration).Unix()))
			program, _, _ := strings.Cut(t.Event.Program, "|")
			e := &types.Event{Time: now(), Kind: functionSetEvents[fs], Status: t.To.String(), MRID: t.Event.MRID,
				Resource: program, Start: &start, End: &end}
			if b, ok := ieee.BaseOf(t.Event.Value); ok {
				e.Settings = ieee.Settings(b)
			}
			w.Write(e)
			return nil
		}
	}
	cfg := agent.Config{
		Client: d.Client, Identity: d.Identity, PIN: c.PIN, VerifyPIN: c.PIN != 0, PollRate: c.PollRate,
		OnDERControl: transition(agent.DER), OnEndDeviceControl: transition(agent.DRLC),
		OnTextMessage: transition(agent.Messaging), OnTimeTariffInterval: transition(agent.Pricing),
		OnSupplyInterruptionOverride: transition(agent.Prepayment), OnFlowReservation: transition(agent.FlowReservation),
		OnDefaultDERControl: func(_ context.Context, doc any) error {
			e := &types.Event{Time: now(), Kind: "default_control"}
			if b, ok := ieee.BaseOf(doc); ok {
				e.Settings = ieee.Settings(b)
			}
			if h, ok := doc.(ieee20305.Hrefer); ok {
				e.Href = h.GetHref()
			}
			w.Write(e)
			return nil
		},
		OnAssignments: func(_ context.Context, f []*ieee20305.FunctionSetAssignments) error {
			started.Do(func() {
				e := &types.Event{Time: now(), Kind: "started", LFDI: d.Identity.LFDI.String()}
				if a != nil {
					st := a.State()
					if st.EndDevice != nil {
						e.Href = st.EndDevice.GetHref()
					}
					if st.Registration != nil {
						e.Message = fmt.Sprintf("registered with PIN %d", st.Registration.PIN)
					}
				}
				w.Write(e)
			})
			w.Write(&types.Event{Time: now(), Kind: "assignments", Message: fmt.Sprintf("%d FunctionSetAssignments", len(f))})
			return nil
		},
		Metrics: agentMetrics{w: w, polls: c.Polls},
		Logger:  agentLog{w: w},
	}
	if c.Power != 0 {
		cfg.MirrorUsagePoint = powerMirror(d, "ieee20305ctl", c.Power)
		cfg.PostRate = c.PostRate
		cfg.Readings = func(context.Context) ([]ieee20305.MirrorMeterReading, error) {
			return powerMirror(d, "ieee20305ctl", c.Power).MirrorMeterReading, nil
		}
	}
	if c.Listen != "" {
		cfg.NotificationURI = c.NotifyURL
		cfg.SubscribedPollRate = c.Subscribed
	}
	ag, err := agent.New(cfg)
	if err != nil {
		return 0, errs.InvalidInput(errs.CodeInvalidConfig, err.Error(), err)
	}
	a = ag
	if c.Listen != "" {
		mux := http.NewServeMux()
		mux.Handle("/notify", a.NotificationHandler())
		local, stop, err := listen(ctx, c.Listen, d.Cert, d, c.Anonymous, c.MaxConns, mux)
		if err != nil {
			return 0, err
		}
		stopListener = stop
		w.Write(&types.Event{Time: now(), Kind: "listening", Address: local})
	}
	if err := a.Run(ctx); err != nil && ctx.Err() == nil {
		return 0, conn.Classify(err, false)
	}
	return errs.ExitOK, nil
}

// stoppableAgent is the agent as closeAgent sees it.
type stoppableAgent interface {
	Close()
	AbandonedCallbacks() int
	DroppedObservations() uint64
}

// closeAgent closes a and waits, at most closeTimeout in all, for it and
// for the goroutines it left running (its log records and poll reports
// still queued, which become records), then reports what it abandons and
// the agent's records it dropped.
func closeAgent(a stoppableAgent, w *emit.Writer) {
	deadline := time.Now().Add(closeTimeout)
	done := make(chan struct{})
	go func() {
		a.Close()
		close(done)
	}()
	t := time.NewTimer(closeTimeout)
	defer t.Stop()
	select {
	case <-done:
		n := a.AbandonedCallbacks()
		for n > 0 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
			n = a.AbandonedCallbacks()
		}
		if n > 0 {
			w.Write(&types.Event{Time: now(), Kind: "warning", Message: fmt.Sprintf("stopping: %d callbacks of the agent were still running and are abandoned", n)})
		}
	case <-t.C:
		w.Write(&types.Event{Time: now(), Kind: "warning", Message: fmt.Sprintf("stopping: the agent did not stop within %s; its work is abandoned", closeTimeout)})
	}
	if n := a.DroppedObservations(); n > 0 {
		w.Write(&types.Event{Time: now(), Kind: "observations_dropped", Dropped: int64(min(n, math.MaxInt64)), //nolint:gosec // bounded above
			Message: fmt.Sprintf("%d poll reports and log records of the agent not written: the agent's queue of them was full", n)})
	}
}
