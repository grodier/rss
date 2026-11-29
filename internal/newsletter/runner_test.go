package newsletter

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/grodier/rss/internal/rss"
)

// fakeStore hands out queued emails in order, then rss.ErrNoRecord, saves
// with save, and reports what the runner did on its channels.
type fakeStore struct {
	mu     sync.Mutex
	queued []rss.InboundEmail
	save   func(userID string, d rss.NewsletterDecision) (rss.Outcome, error)

	saved   chan savedDecision
	failed  chan failedEmail
	deleted chan string
}

type savedDecision struct {
	userID string
	d      rss.NewsletterDecision
}

type failedEmail struct {
	id, msg string
	retryAt time.Time
	keepFor time.Duration
}

func newFakeStore(save func(string, rss.NewsletterDecision) (rss.Outcome, error), queued ...rss.InboundEmail) *fakeStore {
	if save == nil {
		save = func(string, rss.NewsletterDecision) (rss.Outcome, error) { return rss.OutcomeNewsletter, nil }
	}
	return &fakeStore{
		queued:  queued,
		save:    save,
		saved:   make(chan savedDecision, 10),
		failed:  make(chan failedEmail, 10),
		deleted: make(chan string, 10),
	}
}

func (s *fakeStore) ClaimInbound(ctx context.Context, lease time.Duration) (rss.InboundEmail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queued) == 0 {
		return rss.InboundEmail{}, rss.ErrNoRecord
	}
	in := s.queued[0]
	s.queued = s.queued[1:]
	return in, nil
}

func (s *fakeStore) FailInbound(ctx context.Context, id, msg string, retryAt time.Time, keepFor time.Duration) (int64, error) {
	s.failed <- failedEmail{id, msg, retryAt, keepFor}
	return 0, nil
}

func (s *fakeStore) DeleteInbound(ctx context.Context, id string) error {
	s.deleted <- id
	return nil
}

func (s *fakeStore) SaveNewsletter(ctx context.Context, userID string, d rss.NewsletterDecision) (rss.Outcome, error) {
	s.saved <- savedDecision{userID, d}
	return s.save(userID, d)
}

// fakeObserver records the outcomes the runner observes.
type fakeObserver struct {
	outcomes chan string
}

func (o *fakeObserver) Observe(runner, outcome string, d time.Duration) {
	if runner != "newsletter" {
		outcome = runner + ":" + outcome
	}
	o.outcomes <- outcome
}

// raw reads fixture name's raw message.
func raw(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// inbound is a claimed email of fixture name for the test reader, at their
// newsletter address.
func inbound(t *testing.T, id, name string) rss.InboundEmail {
	t.Helper()
	return rss.InboundEmail{
		ID:           id,
		UserID:       "u1",
		AccountEmail: testReader,
		LocalPart:    "reader.k7x2m9",
		Raw:          raw(t, name),
		ReceivedAt:   time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC),
		Attempts:     1,
	}
}

// start runs a runner on store until the test ends, and returns its
// observer.
func start(t *testing.T, store Store) *fakeObserver {
	t.Helper()
	obs := &fakeObserver{outcomes: make(chan string, 10)}
	r := &Runner{Store: store, Domain: "in.example.com", Metrics: obs, PollInterval: 10 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Run() = %v", err)
		}
	})
	return obs
}

// receive waits for a value on ch.
func receive[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
		panic("unreachable")
	}
}

func TestRunnerPassesDecideTheReader(t *testing.T) {
	newsletter := inbound(t, "e1", "view-online.eml")
	forward := inbound(t, "e2", "manual-forward.eml")
	elsewhere := inbound(t, "e3", "view-online.eml")
	elsewhere.LocalPart = "someone.else"
	store := newFakeStore(nil, newsletter, forward, elsewhere)
	start(t, store)

	got := receive(t, store.saved, "the newsletter's decision")
	if got.userID != "u1" {
		t.Errorf("SaveNewsletter userID = %q, want u1", got.userID)
	}
	// The time received is the article's.
	if !got.d.Article.PublishedAt.Equal(newsletter.ReceivedAt) {
		t.Errorf("PublishedAt = %v, want the time received %v", got.d.Article.PublishedAt, newsletter.ReceivedAt)
	}
	// Sent to the newsletter address: its unsubscribe link counts.
	if got.d.Fields.Forwarded || got.d.Fields.UnsubscribeURL == "" {
		t.Errorf("Fields = %+v, want sent to the reader's address", got.d.Fields)
	}

	// From the reader's account address: a hand-forward.
	if got := receive(t, store.saved, "the forward's decision"); got.d.Kind != string(ManualForward) {
		t.Errorf("Kind = %q, want %q: the account address wasn't passed", got.d.Kind, ManualForward)
	}

	// Sent to another address: forwarded from the reader's inbox.
	if got := receive(t, store.saved, "the other address's decision"); !got.d.Fields.Forwarded || got.d.Fields.UnsubscribeURL != "" {
		t.Errorf("Fields = %+v, want forwarded", got.d.Fields)
	}
}

func TestRunnerOutcomes(t *testing.T) {
	outcomes := []rss.Outcome{rss.OutcomeNewsletter, rss.OutcomeHeld, rss.OutcomeFailedAuth, rss.OutcomeMuted}
	for _, want := range outcomes {
		t.Run(string(want), func(t *testing.T) {
			store := newFakeStore(func(string, rss.NewsletterDecision) (rss.Outcome, error) { return want, nil },
				inbound(t, "e1", "pass.eml"))
			obs := start(t, store)
			if got := receive(t, obs.outcomes, "an outcome"); got != string(want) {
				t.Errorf("observed %q, want %q", got, want)
			}
			if id := receive(t, store.deleted, "a delete"); id != "e1" {
				t.Errorf("deleted %q, want e1", id)
			}
		})
	}
}

func TestRunnerReaderGone(t *testing.T) {
	store := newFakeStore(func(string, rss.NewsletterDecision) (rss.Outcome, error) { return "", rss.ErrNoRecord },
		inbound(t, "e1", "pass.eml"))
	obs := start(t, store)
	if got := receive(t, obs.outcomes, "an outcome"); got != string(rss.OutcomeMuted) {
		t.Errorf("observed %q, want muted", got)
	}
	if id := receive(t, store.deleted, "a delete"); id != "e1" {
		t.Errorf("deleted %q, want e1", id)
	}
	select {
	case f := <-store.failed:
		t.Errorf("failed %+v, want deleted", f)
	default:
	}
}

// sqlError is a database error whose message quotes a value, as Postgres's
// can.
type sqlError struct{ state string }

func (e sqlError) Error() string    { return `pq: invalid input "secret-subject"` }
func (e sqlError) SQLState() string { return e.state }

func TestRunnerFailures(t *testing.T) {
	// A header line without a colon: net/mail's error quotes it.
	unreadable := "Subject secret-subject\r\nFrom: someone@example.com\r\n\r\nsecret-body\r\n"
	tests := []struct {
		name     string
		raw      []byte
		attempts int
		save     func(string, rss.NewsletterDecision) (rss.Outcome, error)
		wantMsg  string
		wantWait time.Duration
	}{
		{"unreadable", []byte(unreadable), 1, nil, "parse: the message's headers can't be read", time.Minute},
		{"database error", raw(t, "pass.eml"), 3,
			func(string, rss.NewsletterDecision) (rss.Outcome, error) { return "", sqlError{"22P02"} },
			"save: database error 22P02", 4 * time.Minute},
		{"other save error", raw(t, "pass.eml"), 9,
			func(string, rss.NewsletterDecision) (rss.Outcome, error) {
				return "", errors.New("boom: secret-subject")
			},
			"save: failed", time.Hour},
		{"timeout", raw(t, "pass.eml"), 2,
			func(string, rss.NewsletterDecision) (rss.Outcome, error) { return "", context.DeadlineExceeded },
			"save: timed out", 2 * time.Minute},
		{"panic", raw(t, "pass.eml"), 1,
			func(string, rss.NewsletterDecision) (rss.Outcome, error) { panic("secret-subject") },
			"panic while processing the email", time.Minute},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := inbound(t, "e1", "pass.eml")
			in.Raw, in.Attempts = tt.raw, tt.attempts
			store := newFakeStore(tt.save, in)
			obs := start(t, store)
			before := time.Now()

			f := receive(t, store.failed, "a failure")
			if f.id != "e1" || f.msg != tt.wantMsg {
				t.Errorf("FailInbound(%q, %q), want e1 with %q", f.id, f.msg, tt.wantMsg)
			}
			if strings.Contains(f.msg, "secret") {
				t.Errorf("last_error %q quotes the email", f.msg)
			}
			if wait := f.retryAt.Sub(before); wait < tt.wantWait-time.Second || wait > tt.wantWait+5*time.Second {
				t.Errorf("retry in %s, want %s", wait, tt.wantWait)
			}
			if f.keepFor != 7*24*time.Hour {
				t.Errorf("keepFor = %s, want 7 days", f.keepFor)
			}
			if got := receive(t, obs.outcomes, "an outcome"); got != string(rss.OutcomeFailed) {
				t.Errorf("observed %q, want failed", got)
			}
			select {
			case id := <-store.deleted:
				t.Errorf("deleted %q, want it kept for a retry", id)
			default:
			}
		})
	}
}

func TestRunnerStopsOnCancel(t *testing.T) {
	store := newFakeStore(nil)
	r := &Runner{Store: store, Domain: "in.example.com", Workers: 3, PollInterval: time.Hour}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run() = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run didn't return after cancel")
	}
}

func TestRunnerFinishesOnShutdown(t *testing.T) {
	saving := make(chan struct{})
	release := make(chan struct{})
	store := newFakeStore(func(string, rss.NewsletterDecision) (rss.Outcome, error) {
		close(saving)
		<-release
		return rss.OutcomeNewsletter, nil
	}, inbound(t, "e1", "pass.eml"))
	r := &Runner{Store: store, Domain: "in.example.com", PollInterval: 10 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()

	receive(t, saving, "the save to start")
	cancel()
	close(release)
	if id := receive(t, store.deleted, "a delete after shutdown began"); id != "e1" {
		t.Errorf("deleted %q, want e1", id)
	}
	if err := receive(t, done, "Run to return"); err != nil {
		t.Errorf("Run() = %v", err)
	}
}

func TestRunnerConfig(t *testing.T) {
	if err := (&Runner{Store: newFakeStore(nil)}).Run(t.Context()); err == nil {
		t.Error("Run() without a Domain = nil, want an error")
	}
	r := &Runner{Store: newFakeStore(nil), Domain: "in.example.com", JobTimeout: time.Minute, Lease: time.Minute}
	if err := r.Run(t.Context()); err == nil {
		t.Error("Run() with Lease <= JobTimeout = nil, want an error")
	}
}

func TestRetryDelay(t *testing.T) {
	for attempts, want := range map[int]time.Duration{1: time.Minute, 2: 2 * time.Minute, 3: 4 * time.Minute, 7: time.Hour, 50: time.Hour} {
		if got := retryDelay(attempts); got != want {
			t.Errorf("retryDelay(%d) = %s, want %s", attempts, got, want)
		}
	}
}
