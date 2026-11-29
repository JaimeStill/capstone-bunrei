package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strconv"
	"time"

	"github.com/standards-lab/docinfer"
	"github.com/standards-lab/docinfer/job"
	"github.com/standards-lab/docproc/dispatch"
	"github.com/standards-lab/go-core/event"
	"github.com/standards-lab/go-messaging"

	"github.com/JaimeStill/capstone-bunrei/client"
	"github.com/JaimeStill/capstone-bunrei/runners"
)

var (
	errNoDone     = errors.New("the run ended without its Done")
	errFenced     = errors.New("the attempt is fenced")
	errCancelled  = fmt.Errorf("the job's cancellation is requested: %w", errFenced)
	errSuperseded = fmt.Errorf("a newer attempt started the job: %w", errFenced)
	errUnfenced   = errors.New("the attempt is not fenced")

	errNoDeadLetter = errors.New("the delivery carries no dead letter")
)

// Resolver resolves the docinfer job runner an attempt of a processing profile starts on.
type Resolver interface {
	// Attempt resolves the prompts the profile name names, a versioned profile name, sends now,
	// marking each active prompt override it resolves used, and returns the replica's runner
	// whose pipeline sends them, with that pipeline's resolved docinfer Profile, and whether the
	// replica serves the profile.
	Attempt(ctx context.Context, name string) (runners.Resolved, bool, error)
}

// Inputs is the store a job's input is staged in by its SHA-256.
type Inputs interface {
	// Open opens the content whose SHA-256 is sha256; a miss matches fs.ErrNotExist.
	Open(ctx context.Context, sha256 string) (io.ReadCloser, error)
}

// WorkerConfig is what [NewWorker] builds a [Worker] from.
type WorkerConfig struct {
	// Resolver resolves each attempt's runner and the resolved docinfer Profile started carries.
	Resolver Resolver
	// Inputs is the store the job's input is staged in.
	Inputs Inputs
	// Worker is the work queue's worker group the Worker handles deliveries of: its Final marks a
	// job's last delivery, and its AckWait, as Normalize defaults it, bounds the append of
	// attempt.failed once a delivery's context has ended.
	Worker messaging.Worker
	// Replica is the host name started carries.
	Replica string
}

// Worker is the work queue's handler: it runs each delivered job through its profile's docinfer
// job runner, and records the attempt on the job's subject through the job root.
type Worker struct {
	root  *Service
	cfg   WorkerConfig
	bound time.Duration
}

// NewWorker constructs the work queue's handler over root, the job root, and cfg. Construction
// performs no I/O. A nil root, Resolver, or Inputs is a wiring defect and panics.
func NewWorker(root *Service, cfg WorkerConfig) *Worker {
	switch {
	case root == nil:
		panic("jobs: NewWorker: nil job root")
	case cfg.Resolver == nil:
		panic("jobs: NewWorker: nil Resolver")
	case cfg.Inputs == nil:
		panic("jobs: NewWorker: nil Inputs")
	}
	return &Worker{root: root, cfg: cfg, bound: cfg.Worker.Normalize().AckWait}
}

type attempt struct {
	id      string
	held    Fold
	number  int
	index   int
	started string
	seq     uint64
	runner  *job.Runner
	final   bool
	parts   map[string]string
}

// Handle runs the delivery of work, the function go-messaging's Runtime.Work hands each job of the
// work queue, and returns its outcome: nil acknowledges the job, an error marked by
// event.Permanent dead-letters it, and any other error redelivers it, or on the job's last
// delivery dead-letters it.
//
// Handle first loads the job and, unless it has ended or its cancellation is requested, resolves
// its attempt through the Resolver: the prompts the job's profile sends now, each active prompt
// override marked used, and the runner whose pipeline sends them with its resolved Profile, one
// value. A job whose profile the replica has no runner for fails the attempt with ErrUnserved,
// as transient, and an error of the resolution fails it as transient too; nothing is appended.
// Handle then decides from the job as folded, in one guarded append:
//
//   - a job that has ended is acknowledged, and nothing is appended;
//   - a job whose cancellation is requested gets cancelled, caused by its cancel_requested, and is
//     acknowledged without starting;
//   - any other job gets started, caused by its queued: the delivery's attempt, the Replica, and
//     the resolved Profile.
//
// A job with no events, or whose ID is no UUID, is refused as permanent.
//
// The attempt then runs the job's input, opened from Inputs by its SHA-256, through the resolved
// runner, which it keeps to its end whatever the profile's runner becomes, After at the job's last
// checkpoint, the queued event's three extracts, and Final when the delivery is the worker's last.
// Each update the run yields appends its event, carrying the update's JSON unchanged: a part's own
// dispatch event appends part, an output's output, and a warning's warning; an Inference appends
// inference, a Batch batch, with its Digest as batchdigest and its chunk count as batchchunks,
// and a Checkpoint checkpoint. A Progress appends nothing. A part's event ID is a UUIDv7 the
// attempt mints when it first sees the part's ID, from any update naming the part or naming it as
// a parent, and the part's own event, which docinfer yields after its outputs', warnings', and
// children's, carries it; no ID carries over to another attempt, so a causationid can name a part
// event its attempt never appended. A part is caused by its parent part's event, and the input,
// which has no parent, by the attempt's started; an output, a warning, or an inference by its
// part's event; a batch and a checkpoint by the started. Its Done appends completed, caused by the
// started, whose Manifest is the job's Results, every attempt's batches counted, with the
// attempt's entry carrying the Done, and acknowledges the job.
//
// While the run lasts, the attempt follows the job's subject, headers only, from its started, and
// is fenced by what lands there: a cancel_requested ends the run, appends cancelled, caused by the
// cancel_requested, and acknowledges the job; a newer started, another attempt's, ends the run,
// appends nothing, and acknowledges the job. The attempt holds the job as folded, from the load it
// resolved on to its last append: each append it makes, started, an update's event, completed, or
// attempt.failed, decides from that fold and reads nothing, and only when another write landed
// first reads the job's subject on from the fold's sequence and decides again from the job as
// stored: a job whose cancellation is requested gets cancelled in its place, and a job a newer
// attempt started gets nothing, each fenced the same way. A follow that ends on its own ends
// neither the run nor the attempt, which then learns of a lost stream at its next append.
//
// An attempt that ends without completing, unfenced, returns its error. An error docinfer.Permanent
// recognizes, or ErrInputMissing, returns as permanent, and an append that finds the job ended
// acknowledges it. Any other error, a full disk under the dispatcher's working directory and the
// delivery's context ending included, appends attempt.failed with the attempt and the error,
// caused by the started, and returns the error as transient; on the job's last delivery it
// appends nothing, since the dead letter ends the job. attempt.failed is appended under a context
// detached from the delivery's, bounded by the worker's AckWait.
func (w *Worker) Handle(ctx context.Context, work Work) error {
	a, run, err := w.start(ctx, work.Job)
	switch {
	case errors.Is(err, ErrEnded):
		return nil
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrInvalidID):
		return event.Permanent(err)
	case err != nil:
		return err
	case !run:
		return nil
	}
	runCtx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	followCtx, unfollow := context.WithCancel(runCtx)
	followed := make(chan struct{})
	go func() {
		defer close(followed)
		w.follow(followCtx, a.id, a.seq, stop)
	}()
	done, err := w.run(runCtx, &a)
	unfollow()
	<-followed
	if errors.Is(context.Cause(runCtx), errFenced) {
		err = errors.Join(err, context.Cause(runCtx))
	}
	return w.end(ctx, &a, done, err)
}

func (w *Worker) follow(ctx context.Context, id string, after uint64, stop context.CancelCauseFunc) {
	for entry, err := range w.root.follow(ctx, id, after) {
		if err != nil {
			return
		}
		switch entry.Event.Type {
		case client.TypeCancelRequested:
			stop(errCancelled)
			return
		case client.TypeStarted:
			stop(errSuperseded)
			return
		}
	}
}

func (w *Worker) resolve(ctx context.Context, id string) (Fold, runners.Resolved, error) {
	j, last, err := w.root.Load(ctx, id)
	held := Fold{Job: j, Sequence: last}
	if err != nil || j.Ended() || j.CancelRequested {
		return held, runners.Resolved{}, err
	}
	resolved, ok, err := w.cfg.Resolver.Attempt(ctx, j.Profile)
	switch {
	case err != nil:
		return Fold{}, runners.Resolved{}, fmt.Errorf("job %s, profile %q: %w", id, j.Profile, err)
	case !ok:
		return Fold{}, runners.Resolved{}, fmt.Errorf("job %s, profile %q: %w", id, j.Profile, ErrUnserved)
	}
	return held, resolved, nil
}

func (w *Worker) start(ctx context.Context, id string) (attempt, bool, error) {
	a := attempt{id: id, number: messaging.Attempt(ctx), final: w.cfg.Worker.Final(ctx), parts: map[string]string{}}
	held, resolved, err := w.resolve(ctx, id)
	if err != nil {
		return attempt{}, false, err
	}
	appended, err := w.root.AppendFrom(ctx, held, func(j Job) (event.Event, error) {
		switch {
		case j.Sequence == 0:
			return event.Event{}, fmt.Errorf("job %s: %w", id, ErrNotFound)
		case j.CancelRequested:
			return event.Event{Type: client.TypeCancelled, Extensions: map[string]string{client.ExtCausation: j.cancelRequest}}, nil
		}
		a.runner = resolved.Runner
		data, err := json.Marshal(client.Started{Attempt: a.number, Replica: w.cfg.Replica, Profile: resolved.Profile})
		if err != nil {
			return event.Event{}, fmt.Errorf("job %s: started: %w", id, err)
		}
		return event.Event{Type: client.TypeStarted, Data: data, Extensions: map[string]string{client.ExtCausation: j.queuedEvent}}, nil
	})
	if err != nil {
		return attempt{}, false, err
	}
	if appended.Event.Type != client.TypeStarted {
		return attempt{}, false, nil
	}
	a.held, a.started, a.seq, a.index = appended.Fold, appended.Event.ID, appended.Sequence, len(appended.Job.Attempts)-1
	return a, true, nil
}

func (w *Worker) run(ctx context.Context, a *attempt) (*job.Done, error) {
	q := a.held.Job.queued
	r, err := w.cfg.Inputs.Open(ctx, q.SHA256)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("job %s, input %s: %w: %w", a.id, q.SHA256, ErrInputMissing, err)
	}
	if err != nil {
		return nil, fmt.Errorf("job %s, input %s: %w", a.id, q.SHA256, err)
	}
	defer func() { _ = r.Close() }()
	in := dispatch.Input{Reader: r, SHA256: q.SHA256, Name: q.Name, MIME: q.MediaType, After: a.held.Job.Checkpoint}
	opts := docinfer.Options{Extract: q.Extract, Document: q.Document, Timeline: q.Timeline, Final: a.final}
	for u, err := range a.runner.Run(ctx, in, opts) {
		if err != nil {
			return nil, fmt.Errorf("job %s: %w", a.id, err)
		}
		if u.Done != nil {
			return u.Done, nil
		}
		e, ok, err := w.update(a, u)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if err := w.guarded(ctx, a, func(Job) (event.Event, error) { return e, nil }); err != nil {
			return nil, err
		}
	}
	return nil, fmt.Errorf("job %s: %w", a.id, errNoDone)
}

func (w *Worker) update(a *attempt, u job.Update) (event.Event, bool, error) {
	var e event.Event
	var err error
	switch {
	case u.Event != nil && u.Event.Output != nil:
		e, err = a.event(client.TypeOutput, u.Event, w.part(a, u.Event.Part.ID))
	case u.Event != nil && u.Event.Warning != nil:
		e, err = a.event(client.TypeWarning, u.Event, w.part(a, u.Event.Part.ID))
	case u.Event != nil:
		cause := a.started
		if u.Event.Part.Parent != "" {
			cause = w.part(a, u.Event.Part.Parent)
		}
		e, err = a.event(client.TypePart, u.Event, cause)
		e.ID = w.part(a, u.Event.Part.ID)
	case u.Inference != nil:
		e, err = a.event(client.TypeInference, u.Inference, w.part(a, u.Inference.Part))
	case u.Batch != nil:
		if e, err = a.event(client.TypeBatch, u.Batch, a.started); err == nil {
			e.Extensions[client.ExtBatchDigest] = u.Batch.Digest()
			e.Extensions[client.ExtBatchChunks] = strconv.Itoa(len(u.Batch.Chunks))
		}
	case u.Checkpoint != nil:
		e, err = a.event(client.TypeCheckpoint, u.Checkpoint, a.started)
	default:
		return event.Event{}, false, nil
	}
	return e, err == nil, err
}

func (w *Worker) part(a *attempt, id string) string {
	minted, ok := a.parts[id]
	if !ok {
		minted = w.root.ids()
		a.parts[id] = minted
	}
	return minted
}

func (w *Worker) end(ctx context.Context, a *attempt, done *job.Done, err error) error {
	if err == nil {
		if err = w.complete(ctx, a, done); err == nil {
			return nil
		}
	}
	switch {
	case errors.Is(err, ErrEnded):
		return nil
	case errors.Is(err, errFenced):
		return w.fence(ctx, a)
	case docinfer.Permanent(err), errors.Is(err, ErrInputMissing):
		return event.Permanent(err)
	case a.final:
		return err
	}
	failCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), w.bound)
	defer cancel()
	ferr := w.append(failCtx, a, client.TypeAttemptFailed, client.AttemptFailed{Attempt: a.number, Error: err.Error()})
	switch {
	case errors.Is(ferr, errFenced):
		return w.fence(failCtx, a)
	case ferr != nil && !errors.Is(ferr, ErrEnded):
		return errors.Join(err, ferr)
	}
	return err
}

func (w *Worker) fence(ctx context.Context, a *attempt) error {
	_, err := w.root.Append(ctx, a.id, a.guard(func(Job) (event.Event, error) {
		return event.Event{}, fmt.Errorf("job %s: %w", a.id, errUnfenced)
	}))
	if err == nil || errors.Is(err, errSuperseded) || errors.Is(err, ErrEnded) {
		return nil
	}
	return err
}

func (w *Worker) complete(ctx context.Context, a *attempt, done *job.Done) error {
	return w.guarded(ctx, a, func(j Job) (event.Event, error) {
		m := j.Results()
		m.Attempts[a.index].Done = done
		return a.event(client.TypeCompleted, m, a.started)
	})
}

func (w *Worker) append(ctx context.Context, a *attempt, typ string, v any) error {
	return w.guarded(ctx, a, func(Job) (event.Event, error) { return a.event(typ, v, a.started) })
}

func (w *Worker) guarded(ctx context.Context, a *attempt, decide Decide) error {
	appended, err := w.root.AppendFrom(ctx, a.held, a.guard(decide))
	if err != nil {
		return err
	}
	a.held = appended.Fold
	if appended.Event.Type == client.TypeCancelled {
		return fmt.Errorf("job %s: %w", a.id, errCancelled)
	}
	return nil
}

func (a attempt) guard(decide Decide) Decide {
	return func(j Job) (event.Event, error) {
		switch {
		case len(j.Attempts)-1 != a.index:
			return event.Event{}, fmt.Errorf("job %s: %w", a.id, errSuperseded)
		case j.CancelRequested:
			return event.Event{Type: client.TypeCancelled, Extensions: map[string]string{client.ExtCausation: j.cancelRequest}}, nil
		}
		return decide(j)
	}
}

func (a attempt) event(typ string, v any, cause string) (event.Event, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return event.Event{}, fmt.Errorf("job %s: %s: %w", a.id, typ, err)
	}
	return event.Event{Type: typ, Data: data, Extensions: map[string]string{client.ExtCausation: cause}}, nil
}

const noOutcome = "the job's last attempt ended with no outcome"

// DeadLetters is the dead-letter queue's handler: it ends each job the work queue dead-lettered,
// appending failed on the job's subject through the job root.
type DeadLetters struct {
	root *Service
}

// NewDeadLetters constructs the dead-letter queue's handler over root, the job root.
// Construction performs no I/O. A nil root is a wiring defect and panics.
func NewDeadLetters(root *Service) *DeadLetters {
	if root == nil {
		panic("jobs: NewDeadLetters: nil job root")
	}
	return &DeadLetters{root: root}
}

// Handle ends the job of the dead letter work, the function go-messaging's Runtime.Work hands each
// dead letter of the dead-letter worker group, and returns its outcome as [Worker.Handle] does.
//
// Handle appends failed, in one guarded append, with the attempt count and the last error of the
// dead letter's headers, as messaging.DeadLetterOf reads them; a last attempt that ended with no
// outcome gives the error "the job's last attempt ended with no outcome". failed is caused by the
// job's last started, and carries no causationid when the job never started. A job that has
// ended is acknowledged, and nothing is appended.
//
// A delivery whose context carries no dead letter, and a job with no events or whose ID is no
// UUID, is refused as permanent. Any other error, the journal's included, returns as transient,
// so the dead letter is redelivered under the dead-letter worker group's policy, and on its last
// delivery is dead-lettered onto the group's DeadLetter.
func (d *DeadLetters) Handle(ctx context.Context, work Work) error {
	letter, ok := messaging.DeadLetterOf(ctx)
	if !ok {
		return event.Permanent(fmt.Errorf("job %s: %w", work.Job, errNoDeadLetter))
	}
	failed := client.Failed{Attempt: letter.Attempts, Error: letter.Err}
	if !letter.Errored {
		failed.Error = noOutcome
	}
	data, err := json.Marshal(failed)
	if err != nil {
		return fmt.Errorf("job %s: failed: %w", work.Job, err)
	}
	_, err = d.root.Append(ctx, work.Job, func(j Job) (event.Event, error) {
		if j.Sequence == 0 {
			return event.Event{}, fmt.Errorf("job %s: %w", work.Job, ErrNotFound)
		}
		e := event.Event{Type: client.TypeFailed, Data: data}
		if j.startedEvent != "" {
			e.Extensions = map[string]string{client.ExtCausation: j.startedEvent}
		}
		return e, nil
	})
	switch {
	case errors.Is(err, ErrEnded):
		return nil
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrInvalidID):
		return event.Permanent(err)
	}
	return err
}
