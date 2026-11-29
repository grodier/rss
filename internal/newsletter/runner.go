package newsletter

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/grodier/rss/internal/rss"
)

const (
	defaultWorkers       = 1
	defaultPollInterval  = 5 * time.Second
	defaultJobTimeout    = 30 * time.Second
	defaultLease         = 2 * time.Minute
	defaultKeepFailedFor = 7 * 24 * time.Hour

	// maxRetryDelay caps the wait between attempts (see retryDelay).
	maxRetryDelay = time.Hour

	// recordTimeout bounds deleting or failing a row, which uses a fresh
	// context so an expired job context doesn't prevent it.
	recordTimeout = 5 * time.Second
)

// Store holds received emails and saves what they become; satisfied by
// *psql.InboundRepository.
type Store interface {
	// ClaimInbound leases the received email due soonest and counts the
	// attempt; rss.ErrNoRecord when nothing is due.
	ClaimInbound(ctx context.Context, lease time.Duration) (rss.InboundEmail, error)
	// FailInbound records a failed attempt and leaves the email until
	// retryAt, then deletes every failed email received over keepFor ago,
	// returning how many it deleted.
	FailInbound(ctx context.Context, id, msg string, retryAt time.Time, keepFor time.Duration) (int64, error)
	// DeleteInbound deletes a processed email.
	DeleteInbound(ctx context.Context, id string) error
	// SaveNewsletter carries out a decision for the reader (#886).
	SaveNewsletter(ctx context.Context, userID string, d rss.NewsletterDecision) (rss.Outcome, error)
}

// JobObserver counts the runner's jobs; satisfied by *metrics.Jobs.
type JobObserver interface {
	Observe(runner, outcome string, d time.Duration)
}

// Runner turns received emails into newsletter articles with a pool of
// workers: it claims each waiting email, reads it with Parse, judges it with
// Decide, saves it with the Store's SaveNewsletter and deletes it. An email
// that fails is retried with backoff, and failed emails are deleted a week
// after they arrived. Zero values use the defaults; Domain is required.
type Runner struct {
	Store         Store
	Domain        string // -newsletter-domain: readers' addresses are <local part>@Domain
	Logger        *slog.Logger
	Metrics       JobObserver   // counts emails by rss.Outcome; nil counts nothing
	Workers       int           // default 1
	PollInterval  time.Duration // default 5s; wait after finding nothing due
	JobTimeout    time.Duration // default 30s
	Lease         time.Duration // default 2m (must exceed JobTimeout)
	KeepFailedFor time.Duration // default 7 days; failed emails received longer ago are deleted
}

// Run runs Workers goroutines until ctx is canceled, and returns after they
// have all stopped. A worker processing an email when ctx is canceled
// finishes it first, within JobTimeout: saving it is one short transaction.
func (r *Runner) Run(ctx context.Context) error {
	r.setDefaults()
	if r.Domain == "" {
		return errors.New("newsletter: Domain must be set")
	}
	if r.Lease <= r.JobTimeout {
		return fmt.Errorf("newsletter: Lease (%s) must exceed JobTimeout (%s)", r.Lease, r.JobTimeout)
	}

	r.Logger.Info("newsletter runner started", "workers", r.Workers)
	var wg sync.WaitGroup
	for range r.Workers {
		wg.Go(func() { r.work(ctx) })
	}
	wg.Wait()
	return nil
}

func (r *Runner) setDefaults() {
	if r.Logger == nil {
		r.Logger = slog.New(slog.DiscardHandler)
	}
	if r.Workers <= 0 {
		r.Workers = defaultWorkers
	}
	if r.PollInterval <= 0 {
		r.PollInterval = defaultPollInterval
	}
	if r.JobTimeout <= 0 {
		r.JobTimeout = defaultJobTimeout
	}
	if r.Lease <= 0 {
		r.Lease = defaultLease
	}
	if r.KeepFailedFor <= 0 {
		r.KeepFailedFor = defaultKeepFailedFor
	}
}

func (r *Runner) work(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}

		in, err := r.Store.ClaimInbound(ctx, r.Lease)
		if err != nil {
			if !errors.Is(err, rss.ErrNoRecord) && ctx.Err() == nil {
				r.Logger.Error("newsletter: claim next email", "error", err)
			}
			if !r.wait(ctx) {
				return
			}
			continue
		}

		r.process(ctx, in)
	}
}

// wait sleeps for PollInterval and reports whether ctx is still live.
func (r *Runner) wait(ctx context.Context) bool {
	t := time.NewTimer(r.PollInterval)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// process handles one email and records what became of it: deleted once
// it's saved or dropped, or failed with a retry time. Nothing recorded
// carries the email's headers or body: the admin shows last_error, and never
// a sender or subject. Only a panic's value is logged as it is.
func (r *Runner) process(ctx context.Context, in rss.InboundEmail) {
	start := time.Now()
	jobCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.JobTimeout)
	outcome, err := r.handle(jobCtx, in)
	cancel()

	recCtx, cancelRec := context.WithTimeout(context.Background(), recordTimeout)
	defer cancelRec()

	if err != nil {
		r.observe(rss.OutcomeFailed, start)
		msg := failureMessage(err)
		retryAt := time.Now().Add(retryDelay(in.Attempts))
		r.Logger.Warn("newsletter email failed", "id", in.ID, "attempts", in.Attempts, "error", msg, "retry_at", retryAt)
		n, ferr := r.Store.FailInbound(recCtx, in.ID, msg, retryAt, r.KeepFailedFor)
		switch {
		case errors.Is(ferr, rss.ErrNoRecord):
			// Deleted meanwhile: another worker's failure found it over
			// KeepFailedFor old, or its address went.
			r.Logger.Info("newsletter: failed email already deleted", "id", in.ID)
		case ferr != nil:
			r.Logger.Error("newsletter: record failed email", "id", in.ID, "error", ferr)
		case n > 0:
			r.Logger.Info("newsletter: deleted failed emails", "count", n)
		}
		return
	}

	r.observe(outcome, start)
	r.Logger.Info("newsletter email processed", "id", in.ID, "outcome", outcome, "duration", time.Since(start))
	// A row that couldn't be deleted is processed again once its lease
	// runs out, and its article, identified by its Message-ID, isn't added
	// twice.
	if derr := r.Store.DeleteInbound(recCtx, in.ID); derr != nil && !errors.Is(derr, rss.ErrNoRecord) {
		r.Logger.Error("newsletter: delete processed email", "id", in.ID, "error", derr)
	}
}

// observe counts an email that started at start and ended with outcome.
func (r *Runner) observe(outcome rss.Outcome, start time.Time) {
	if r.Metrics != nil {
		r.Metrics.Observe("newsletter", string(outcome), time.Since(start))
	}
}

// handle reads, judges and saves in, returning its outcome. Mail for a
// reader who has gone since it was claimed is muted. A panic is returned as
// an error.
func (r *Runner) handle(ctx context.Context, in rss.InboundEmail) (outcome rss.Outcome, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			r.Logger.Error("newsletter: panic", "id", in.ID, "panic", rec)
			outcome, err = "", errPanic
		}
	}()

	e, err := Parse(in.Raw)
	if err != nil {
		return "", errUnreadable
	}
	d := Decide(e, in.AccountEmail, in.LocalPart+"@"+r.Domain, in.ReceivedAt)
	outcome, err = r.Store.SaveNewsletter(ctx, in.UserID, d)
	if errors.Is(err, rss.ErrNoRecord) {
		return rss.OutcomeMuted, nil
	}
	if err != nil {
		return "", saveError{err}
	}
	return outcome, nil
}

var (
	// errUnreadable is a message Parse can't read. Parse's own error can
	// quote a header line, so it isn't kept.
	errUnreadable = errors.New("parse: the message's headers can't be read")
	errPanic      = errors.New("panic while processing the email")
)

// saveError is SaveNewsletter's error.
type saveError struct{ err error }

func (e saveError) Error() string { return "save: " + e.err.Error() }
func (e saveError) Unwrap() error { return e.err }

// failureMessage is what's recorded of err as the row's last_error: never
// header or body text. A database error's message can quote a value, so
// only its SQLSTATE is kept.
func failureMessage(err error) string {
	var se saveError
	if !errors.As(err, &se) {
		return err.Error()
	}
	var state interface{ SQLState() string }
	switch {
	case errors.Is(se.err, context.DeadlineExceeded):
		return "save: timed out"
	case errors.As(se.err, &state):
		return "save: database error " + state.SQLState()
	default:
		return "save: failed"
	}
}

// retryDelay is how long to wait after a failed attempt (attempts counts it)
// before the next one: 1 minute, doubling each time, capped at an hour.
func retryDelay(attempts int) time.Duration {
	d := time.Minute
	for i := 1; i < attempts && d < maxRetryDelay; i++ {
		d *= 2
	}
	return min(d, maxRetryDelay)
}
