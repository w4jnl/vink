package service

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/w4jnl/vink/internal/checks"
	"github.com/w4jnl/vink/internal/db"
	"github.com/w4jnl/vink/internal/domain"
	"github.com/w4jnl/vink/internal/engine"
)

// SetChecker installs the checker registry that runs pull monitors.
func (s *Service) SetChecker(r *checks.Registry) { s.checker = r }

// SetCheckNow installs the pool's entry point for check now, which holds
// the per-monitor lock. Without it CheckNow runs the check inline.
func (s *Service) SetCheckNow(fn func(ctx context.Context, monitorID string) error) { s.checkNow = fn }

// ListDueChecks returns pull monitors whose next attempt is due.
func (s *Service) ListDueChecks(ctx context.Context, now time.Time, limit int) ([]string, error) {
	return s.db.Read().ListDueChecks(ctx, db.ListDueChecksParams{NextDueAt: ptri(domain.Millis(now)), Limit: int64(limit)})
}

// NextCheckDueAt returns the earliest pending attempt.
func (s *Service) NextCheckDueAt(ctx context.Context) (time.Time, bool, error) {
	ms, err := s.db.Read().NextCheckDueAt(ctx)
	if err != nil || ms == 0 {
		return time.Time{}, false, err
	}
	return domain.FromMillis(ms), true, nil
}

// attempt is one run of the checker with when it started.
type attempt struct {
	at  time.Time
	res checks.Result
}

// runAttempts runs the checker and, on failure, the confirm retries.
func (s *Service) runAttempts(ctx context.Context, m *domain.Monitor) []attempt {
	spec := m.Pull
	var out []attempt
	for i := 0; ; i++ {
		at := s.now()
		res := s.checker.Attempt(ctx, m.Kind, spec)
		out = append(out, attempt{at: at, res: res})
		if res.OK || i >= spec.Confirm.Retries || ctx.Err() != nil {
			return out
		}
		select {
		case <-ctx.Done():
			return out
		case <-time.After(spec.Confirm.Delay.Std()):
		}
	}
}

// observationFrom stores one attempt: the checker's detail plus the
// reason, the warn flag and, inside a confirm sequence, the attempt
// number so the UI can say "confirming (1 of 3)".
func observationFrom(m *domain.Monitor, a attempt, n, total int) *domain.Observation {
	detail := make(map[string]any, len(a.res.Detail)+3)
	for k, v := range a.res.Detail {
		detail[k] = v
	}
	if !a.res.OK || a.res.Warn {
		detail["reason"] = a.res.Reason
	}
	if a.res.Warn {
		detail["warn"] = true
	}
	if total > 1 {
		detail["attempt"] = n
		detail["attempts"] = total
	}
	latency := a.res.LatencyMs
	obs := &domain.Observation{
		ID: domain.NewID(), MonitorID: m.ID, ProjectID: m.ProjectID, At: a.at, Source: "local", Signal: domain.SignalOK, OK: a.res.OK, LatencyMs: &latency, Detail: detail,
	}
	if !a.res.OK {
		obs.Signal = domain.SignalFail
	}
	return obs
}

// RunCheck runs the attempts for one pull monitor and persists them with
// the state machine's decision. The network work happens outside the
// transaction; the monitor is reloaded inside it.
func (s *Service) RunCheck(ctx context.Context, monitorID string, now time.Time) error {
	if s.checker == nil {
		return errors.New("no checker registry configured")
	}
	row, err := s.db.Read().GetMonitorByID(ctx, monitorID)
	if err != nil {
		if db.IsNotFound(err) {
			return nil
		}
		return err
	}
	m, err := monitorFromRow(row)
	if err != nil {
		return err
	}
	if !m.Kind.IsPull() || m.Paused || m.Pull == nil {
		return nil
	}
	attempts := s.runAttempts(ctx, m)
	if len(attempts) == 0 {
		return ctx.Err()
	}
	final := attempts[len(attempts)-1]
	if s.metrics != nil {
		project := m.ProjectID
		if p, err := s.ProjectByID(ctx, m.ProjectID); err == nil {
			project = p.Slug
		}
		for _, a := range attempts {
			s.metrics.Checks.WithLabelValues(project, string(m.Kind), strconv.FormatBool(a.res.OK)).Inc()
			s.metrics.CheckLatency.WithLabelValues(string(m.Kind)).Observe(float64(a.res.LatencyMs) / 1000)
		}
	}
	var decision engine.Decision
	err = s.db.Tx(ctx, func(q *db.Queries) error {
		row, err := q.GetMonitorByID(ctx, monitorID)
		if err != nil {
			if db.IsNotFound(err) {
				return nil
			}
			return err
		}
		cur, err := monitorFromRow(row)
		if err != nil {
			return err
		}
		if cur.Paused {
			return nil
		}
		var last *domain.Observation
		for i, a := range attempts {
			obs := observationFrom(cur, a, i+1, len(attempts))
			if err := insertObservation(ctx, q, obs, nil, ""); err != nil {
				return err
			}
			last = obs
		}
		decision, err = engine.ApplyCheck(cur, last, final.res.OK && final.res.Warn, final.at)
		if err != nil {
			return err
		}
		return s.persistDecision(ctx, q, cur, last, decision, now)
	})
	if err != nil {
		return err
	}
	if decision.Changed {
		s.bus.Publish(engine.MonitorChanged{ProjectID: m.ProjectID, MonitorID: m.ID})
	}
	return nil
}

// checkNowWait is how long check now holds its caller. A check may take
// longer, up to six timeouts and the delays between them; the HTTP server
// ends a response after 60 s, so the answer has to leave before that. The
// default check, at most 40 s, fits.
const checkNowWait = 45 * time.Second

// checkRuns holds the check now runs under way, by monitor id.
type checkRuns struct {
	mu   sync.Mutex
	byID map[string]*checkRun
	wait time.Duration
}

type checkRun struct {
	done chan struct{} // closed when the run ended
	err  error         // set before done closes
}

func newCheckRuns() *checkRuns {
	return &checkRuns{byID: map[string]*checkRun{}, wait: checkNowWait}
}

// startCheckNow runs the check in the background, so that the result is
// stored also when the caller goes away. A run already under way for the
// monitor is joined, not queued behind.
func (s *Service) startCheckNow(ctx context.Context, sc domain.Scope, m *domain.Monitor) *checkRun {
	rs := s.checkRuns
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if r, ok := rs.byID[m.ID]; ok {
		return r
	}
	r := &checkRun{done: make(chan struct{})}
	rs.byID[m.ID] = r
	// time for the scheduled run that may hold the monitor, then this one
	tries := time.Duration(m.Pull.Confirm.Retries)
	one := (tries+1)*m.Pull.Timeout.Std() + tries*m.Pull.Confirm.Delay.Std()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*one+10*time.Second)
	go func() {
		defer cancel()
		r.err = s.checkNowAndRecord(ctx, sc, m)
		if r.err != nil {
			s.log.Error("check now failed", "project_id", sc.ProjectID, "monitor", m.Slug, "err", r.err)
		}
		rs.mu.Lock()
		delete(rs.byID, m.ID)
		rs.mu.Unlock()
		close(r.done)
	}()
	return r
}

func (s *Service) checkNowAndRecord(ctx context.Context, sc domain.Scope, m *domain.Monitor) error {
	run := s.checkNow
	if run == nil {
		run = func(ctx context.Context, id string) error { return s.RunCheck(ctx, id, s.now()) }
	}
	if err := run(ctx, m.ID); err != nil {
		return err
	}
	if err := s.db.Tx(ctx, func(q *db.Queries) error {
		return s.record(ctx, q, sc, projectEntry(sc, "monitor.check", m.Slug, m.ID))
	}); err != nil {
		return err
	}
	s.log.Info("check now", "project_id", sc.ProjectID, "monitor", m.Slug, "actor", sc.Actor)
	return nil
}

// CheckNow runs a pull monitor at once for a member and returns it, fresh
// when the check ended while the caller waited; see StartCheckNow.
func (s *Service) CheckNow(ctx context.Context, sc domain.Scope, slug string) (*domain.Monitor, error) {
	m, _, err := s.StartCheckNow(ctx, sc, slug)
	return m, err
}

// StartCheckNow runs a pull monitor at once for a member and waits for it
// for up to 45 seconds. finished is false when the check is still running
// then, or when the caller went away; it runs to its end either way, and
// the monitor returned is as it was before.
func (s *Service) StartCheckNow(ctx context.Context, sc domain.Scope, slug string) (m *domain.Monitor, finished bool, err error) {
	if err := requireOperate(sc); err != nil {
		return nil, false, err
	}
	m, err = s.MonitorBySlug(ctx, sc, slug)
	if err != nil {
		return nil, false, err
	}
	if !m.Kind.IsPull() {
		return nil, false, (&domain.ValidationError{Errors: []domain.FieldError{{Field: "kind", Msg: "only http, tcp, dns, tls and icmp monitors run checks; heartbeats wait for a ping"}}}).OrNil()
	}
	if m.Paused {
		return nil, false, (&domain.ValidationError{Errors: []domain.FieldError{{Field: "state", Msg: "the monitor is paused; resume it first"}}}).OrNil()
	}
	r := s.startCheckNow(ctx, sc, m)
	timer := time.NewTimer(s.checkRuns.wait)
	defer timer.Stop()
	select {
	case <-r.done:
	case <-timer.C:
		return m, false, nil
	case <-ctx.Done():
		return m, false, nil
	}
	if r.err != nil {
		return nil, false, r.err
	}
	m, err = s.MonitorBySlug(ctx, sc, slug)
	return m, true, err
}

// checkPull applies the instance floor on the interval.
func (s *Service) checkPull(m *domain.Monitor) error {
	if m.Pull == nil || s.cfg.MinInterval <= 0 || m.Pull.Interval >= s.cfg.MinInterval {
		return nil
	}
	return (&domain.ValidationError{Errors: []domain.FieldError{{Field: "interval", Msg: "must be at least " + s.cfg.MinInterval.String() + " on this instance"}}}).OrNil()
}
