package rpc

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"clubmate/internal/kv"
	"clubmate/pkg/contract"
)

const (
	journalLife   = 9 * 24 * time.Hour
	journalTidy   = time.Hour
	journalResult = 1 << 20

	journalSchema = `CREATE TABLE IF NOT EXISTS requests(
	person TEXT NOT NULL,
	device TEXT NOT NULL,
	id TEXT NOT NULL,
	body BLOB NOT NULL,
	done INTEGER NOT NULL,
	answer TEXT NOT NULL,
	at INTEGER NOT NULL,
	PRIMARY KEY(person, device, id)
);`
)

var (
	errNoJournal    = errors.New("requests are not recorded here")
	errOtherRequest = refusedRepeat{}
	errLostOutcome  = OutcomeUnknown(errors.New("the outcome is unknown: Clubmate stopped while this ran. Check the result before you try again."))

	requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

type refusedRepeat struct{}

func (refusedRepeat) Error() string {
	return "this request id was used for another request"
}

func (refusedRepeat) Is(target error) bool {
	return target == ErrDenied
}

type requestKey struct {
	person, device, id string
}

type journal struct {
	db     *sql.DB
	logger *slog.Logger

	mu     sync.Mutex
	live   map[requestKey]*attempt
	tidied time.Time
}

type attempt struct {
	body [sha256.Size]byte
	done chan struct{}
	out  json.RawMessage
	err  error
}

type request struct {
	beforeRun  approvalCheck
	generation string
	by         contract.Subject
	id         string
	repeat     string
	body       any
	check      func(ctx context.Context, again bool) error
}

type answer struct {
	Result  json.RawMessage `json:"result,omitempty"`
	Refused *PluginError    `json:"refused,omitempty"`
}

func openJournal(store *kv.Store, logger *slog.Logger) (*journal, error) {
	if _, err := store.DB().Exec(journalSchema); err != nil {
		return nil, fmt.Errorf("open the request journal: %w", err)
	}
	return &journal{db: store.DB(), logger: logger, live: map[requestKey]*attempt{}}, nil
}

// A new pairing must never join a held attempt or collect its receipt.
func (r *request) bind(ctx context.Context) {
	if !fromFar(ctx) {
		return
	}
	l := lineFrom(ctx)
	l.mu.Lock()
	defer l.mu.Unlock()
	r.generation = l.ticket.Admission.DeviceGeneration
}

func (r request) deviceKey() string {
	if r.generation != "" {
		return r.by.Device + "\x00" + r.generation
	}
	return r.by.Device
}

// A plugin ledger may serve many devices. Reserve a namespace for their
// keys while keeping existing local receipts and the client journal intact.
func (r request) pluginID() string {
	if r.id == "" || (r.by.Local && r.by.Session == "" && r.by.Person == contract.PersonOwner && !strings.HasPrefix(r.id, "dev_")) {
		return r.id
	}
	raw, _ := json.Marshal([4]string{r.by.Person, r.deviceKey(), r.by.Session, r.id})
	digest := sha256.Sum256(raw)
	return fmt.Sprintf("dev_%x", digest[:30])
}

type dispatchKey struct{}

// CheckDispatch repeats the original request's checks after a plugin wait.
// The journal detaches cancellation to record replies to calls already sent.
func CheckDispatch(ctx context.Context) error {
	check, _ := ctx.Value(dispatchKey{}).(func() error)
	if check == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return check()
}

func (s *Server) once(ctx context.Context, r request, run func(ctx context.Context) (json.RawMessage, error)) (json.RawMessage, error) {
	if r.beforeRun != nil || r.generation != "" {
		original := ctx
		check := func() error {
			if r.beforeRun != nil {
				if err := r.beforeRun(); err != nil {
					return err
				}
			}
			if r.generation != "" {
				return s.checkLine(original)
			}
			return nil
		}
		effect := run
		run = func(ctx context.Context) (json.RawMessage, error) {
			if err := check(); err != nil {
				return nil, err
			}
			return effect(context.WithValue(ctx, dispatchKey{}, check))
		}
	}
	if r.check == nil {
		r.check = func(context.Context, bool) error { return nil }
	}
	switch {
	case r.id == "":
		if err := r.check(ctx, false); err != nil {
			return nil, nothingRan(err)
		}
		return run(ctx)
	case !requestIDPattern.MatchString(r.id):
		return nil, invalidParams("requestId is 1 to 64 letters, digits, '-' or '_'")
	case s.journal == nil:
		return nil, errNoJournal
	}
	raw, err := json.Marshal(r.body)
	if err != nil {
		return nil, err
	}
	body := jsontext.Value(raw)
	if err := body.Canonicalize(); err != nil {
		return nil, invalidParams(err.Error())
	}
	key := requestKey{person: r.by.Person, device: r.deviceKey(), id: r.id}
	if r.by.Session != "" {
		key.device += "/" + r.by.Session
	}
	return s.journal.do(ctx, key, sha256.Sum256(body), r, run)
}

// nothingRan is the error of the check before the first run: a check that got no answer leaves no doubt about the outcome.
func nothingRan(err error) error {
	if errors.Is(err, ErrOutcomeUnknown) {
		return fmt.Errorf("%w: it did not answer in time, and nothing was done", ErrPluginUnavailable)
	}
	return err
}

func (j *journal) do(ctx context.Context, key requestKey, body [sha256.Size]byte, r request, run func(ctx context.Context) (json.RawMessage, error)) (json.RawMessage, error) {
	j.mu.Lock()
	a, running := j.live[key]
	if !running {
		a = &attempt{body: body, done: make(chan struct{})}
		j.live[key] = a
	}
	j.mu.Unlock()
	if running && a.body != body {
		return nil, errOtherRequest
	}
	if !running {
		go func() {
			a.out, a.err = j.attempt(context.WithoutCancel(ctx), key, body, r, run)
			j.mu.Lock()
			delete(j.live, key)
			j.mu.Unlock()
			close(a.done)
		}()
	}
	select {
	case <-a.done:
		return a.out, a.err
	case <-ctx.Done():
		return nil, OutcomeUnknown(ctx.Err())
	}
}

func (j *journal) attempt(ctx context.Context, key requestKey, body [sha256.Size]byte, r request, run func(ctx context.Context) (json.RawMessage, error)) (json.RawMessage, error) {
	j.tidy(ctx)
	var (
		was    []byte
		done   bool
		stored string
	)
	err := j.db.QueryRowContext(ctx, `SELECT body, done, answer FROM requests WHERE person = ? AND device = ? AND id = ?`, key.person, key.device, key.id).Scan(&was, &done, &stored)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if err := r.check(ctx, false); err != nil {
			return nil, nothingRan(err)
		}
		if _, err := j.db.ExecContext(ctx, `INSERT INTO requests(person, device, id, body, done, answer, at) VALUES(?, ?, ?, ?, 0, '', ?)`, key.person, key.device, key.id, body[:], time.Now().Unix()); err != nil {
			return nil, fmt.Errorf("record the request: %w", err)
		}
	case err != nil:
		return nil, fmt.Errorf("read the request journal: %w", err)
	case string(was) != string(body[:]):
		return nil, errOtherRequest
	case done:
		return unpack(stored)
	case r.repeat == "":
		return nil, errLostOutcome
	default:
		if err := r.check(ctx, true); err != nil {
			return nil, err
		}
	}
	out, err := run(ctx)
	if kept := j.settle(ctx, key, out, err); kept != nil {
		j.logger.Error("record the answer of a request", "err", kept)
	}
	return out, err
}

func (j *journal) settle(ctx context.Context, key requestKey, out json.RawMessage, err error) error {
	refused, isRefusal := errors.AsType[*PluginError](err)
	switch {
	case errors.Is(err, ErrOutcomeUnknown), isRefusal && refused.Reason == contract.ReasonUnknown, len(out) > journalResult, isRefusal && len(refused.Current) > journalResult:
		return nil
	case err != nil && !isRefusal:
		_, err = j.db.ExecContext(ctx, `DELETE FROM requests WHERE person = ? AND device = ? AND id = ?`, key.person, key.device, key.id)
		return err
	}
	raw, err := json.Marshal(answer{Result: out, Refused: refused})
	if err != nil {
		return err
	}
	_, err = j.db.ExecContext(ctx, `UPDATE requests SET done = 1, answer = ? WHERE person = ? AND device = ? AND id = ?`, string(raw), key.person, key.device, key.id)
	return err
}

func unpack(stored string) (json.RawMessage, error) {
	var a answer
	if err := json.Unmarshal([]byte(stored), &a); err != nil {
		return nil, fmt.Errorf("read the request journal: %w", err)
	}
	if a.Refused != nil {
		return nil, a.Refused
	}
	return a.Result, nil
}

func (j *journal) tidy(ctx context.Context) {
	now := time.Now()
	j.mu.Lock()
	due := now.Sub(j.tidied) >= journalTidy
	if due {
		j.tidied = now
	}
	j.mu.Unlock()
	if due {
		_, _ = j.db.ExecContext(ctx, `DELETE FROM requests WHERE at < ?`, now.Add(-journalLife).Unix())
	}
}
