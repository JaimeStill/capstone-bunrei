package jobs_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"io/fs"
	"iter"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/standards-lab/docinfer"
	"github.com/standards-lab/docinfer/chunk"
	"github.com/standards-lab/docinfer/job"
	"github.com/standards-lab/docinfer/join"
	"github.com/standards-lab/docproc/dispatch"
	"github.com/standards-lab/docproc/dispatch/dispatchtest"
	"github.com/standards-lab/docproc/route"
	"github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-core/event"
	"github.com/standards-lab/go-messaging"
	"github.com/standards-lab/go-messaging/memory"

	"github.com/JaimeStill/capstone-bunrei/client"
	"github.com/JaimeStill/capstone-bunrei/domain/jobs"
	"github.com/JaimeStill/capstone-bunrei/runners"
)

const (
	served   = "standard@1"
	replica  = "replica-a"
	failsafe = 10 * time.Second
)

var echo = &docinfer.Extract{
	Name:   "echo",
	Prompt: "Echo the text.",
	Schema: jsontext.Value(`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"],"additionalProperties":false}`),
}

func hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func messages(n int) string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = "message " + strconv.Itoa(i+1)
	}
	return strings.Join(lines, "\n")
}

type resolver struct {
	mu       sync.Mutex
	served   map[string]runners.Resolved
	err      error
	attempts []string
}

func (r *resolver) Attempt(_ context.Context, name string) (runners.Resolved, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.attempts = append(r.attempts, name)
	if r.err != nil {
		return runners.Resolved{}, true, r.err
	}
	res, ok := r.served[name]
	return res, ok, nil
}

func (r *resolver) asked() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.attempts)
}

type failingContent struct {
	dispatch.Content
	fail func(sha string) error
}

func (c *failingContent) Put(ctx context.Context, sha string, r io.Reader) error {
	if c.fail != nil {
		if err := c.fail(sha); err != nil {
			return err
		}
	}
	return c.Content.Put(ctx, sha, r)
}

type embedding struct {
	text string
	ok   bool
}

type outcome struct {
	attempt    int
	err        error
	embeddings int
}

type workFixture struct {
	broker   *memory.Broker
	root     *jobs.Service
	queue    *memory.Queue
	inputs   *dispatch.MemoryContent
	content  *failingContent
	pipeline *docinfer.Pipeline
	cache    *docinfer.MemoryCache
	group    messaging.Worker
	resolver *resolver
	world    map[string]string

	refuse func(ctx context.Context, text string) aitest.Reply

	mu    sync.Mutex
	asked []embedding
}

func newWorkFixture(t *testing.T) *workFixture {
	t.Helper()
	f := &workFixture{
		broker:  memory.New(),
		queue:   memory.NewQueue(),
		inputs:  dispatch.NewMemoryContent(),
		content: &failingContent{Content: dispatch.NewMemoryContent()},
		cache:   docinfer.NewMemoryCache(),
		group:   messaging.Worker{Name: "work", MaxDeliver: 5, AckWait: time.Second, DeadLetter: "bunrei.work.dead"},
	}
	f.root = jobs.New(f.broker, jobs.Options{})
	f.pipeline = f.newPipeline(t)
	return f
}

func (f *workFixture) newPipeline(t *testing.T) *docinfer.Pipeline {
	t.Helper()
	e := aitest.Serve(t, aitest.Routes{
		Embeddings: func(ctx context.Context, req aitest.EmbeddingRequest) aitest.Reply {
			for _, text := range req.Input {
				if f.refuse != nil {
					if reply := f.refuse(ctx, text); reply != nil {
						f.record(text, false)
						return reply
					}
				}
			}
			vectors := make([][]float32, len(req.Input))
			for i, text := range req.Input {
				vectors[i] = []float32{float32(len(text)), float32(strings.Count(text, " "))}
				f.record(text, true)
			}
			return aitest.EmbeddingsReply{Vectors: vectors, PromptTokens: 3 * len(req.Input)}
		},
		ChatCompletions: func(_ context.Context, req aitest.ChatRequest) aitest.Reply {
			text := req.Messages[len(req.Messages)-1].Text
			return aitest.ChatReply{Chunks: []string{`{"text":` + strconv.Quote(text) + `}`}, PromptTokens: 4, CompletionTokens: 2}
		},
	})
	c, err := ai.New(e.URL(), http.DefaultClient, completions.New(completions.Options{}), ai.Options{})
	if err != nil {
		t.Fatal(err)
	}
	bounds, err := docinfer.NewBounds(1, 1, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	runes := func(_ context.Context, text string) (int, error) { return utf8.RuneCountInString(text), nil }
	p, err := docinfer.New(docinfer.Config{
		Extraction: &docinfer.Extraction{Client: c, Model: "extraction-model", Served: "org/extraction-1", MaxTokens: 100, WindowRunes: 1000},
		Embeddings: docinfer.Embeddings{Client: c, Model: "embedding-model", Served: "org/embedding-1"},
		Chunker:    chunk.Splitter{Bound: 1000, Runes: 1000, Count: runes, Model: "org/embedding-1"},
		Dimensions: 2,
		Cache:      f.cache,
		Bounds:     bounds,
		Pending:    16,
		EmbedBatch: 1,
		BatchBytes: 1,
		Join:       join.Request{WordsPerSecond: 3},
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (f *workFixture) record(text string, ok bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, embedding{text: text, ok: ok})
}

func (f *workFixture) embeddings() []embedding {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.asked)
}

func (f *workFixture) worker(t *testing.T) *jobs.Worker {
	t.Helper()
	d, err := dispatch.New(dispatch.Config{
		Stages:  dispatch.Stages{route.Text: dispatchtest.NewStage(f.world)},
		Index:   dispatch.NewMemoryIndex(0),
		Content: f.content,
		Dir:     t.TempDir(),
		Puts:    2,
	})
	if err != nil {
		t.Fatal(err)
	}
	r, err := job.New(job.Config{Dispatcher: d, Pipeline: f.pipeline, CheckpointEvery: 1})
	if err != nil {
		t.Fatal(err)
	}
	f.resolver = &resolver{served: map[string]runners.Resolved{served: {Runner: r, Profile: f.pipeline.Profile()}}}
	return jobs.NewWorker(f.root, jobs.WorkerConfig{
		Resolver: f.resolver,
		Inputs:   f.inputs,
		Worker:   f.group,
		Replica:  replica,
	})
}

func (f *workFixture) submit(t *testing.T, profile, text string, document *docinfer.Extract, stage bool) string {
	t.Helper()
	return f.enqueue(t, text, client.Queued{Profile: profile, Document: document}, stage)
}

func (f *workFixture) enqueue(t *testing.T, text string, queued client.Queued, stage bool) string {
	t.Helper()
	id := jobID()
	sum := hash(text)
	if stage {
		if err := f.inputs.Put(t.Context(), sum, strings.NewReader(text)); err != nil {
			t.Fatal(err)
		}
	}
	queued.Name, queued.MediaType, queued.Size, queued.SHA256 = "store.txt", "text/plain", int64(len(text)), sum
	q, err := json.Marshal(queued)
	if err != nil {
		t.Fatal(err)
	}
	mustAppend(t, f.root, id, event.Event{Type: client.TypeQueued, Data: q})
	w, err := json.Marshal(jobs.Work{Job: id})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.queue.Enqueue(t.Context(), event.Event{
		ID: id, Source: client.Source, Type: jobs.TypeWork, Subject: id, Time: time.Now(),
		DataContentType: "application/json", Data: w, Extensions: map[string]string{client.ExtCorrelation: id},
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

func (f *workFixture) terminal(o outcome) bool {
	return o.err == nil || event.IsPermanent(o.err) || o.attempt >= f.group.MaxDeliver
}

func (f *workFixture) deliver(t *testing.T, w *jobs.Worker, most int) []outcome {
	t.Helper()
	src, err := f.queue.Subscribe(f.group, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	settled := make(chan outcome, 16)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = src.Receive(ctx, func(hctx context.Context, e event.Event) error {
			var work jobs.Work
			if err := json.Unmarshal(e.Data, &work); err != nil {
				return event.Permanent(err)
			}
			o := outcome{attempt: messaging.Attempt(hctx), embeddings: len(f.embeddings())}
			o.err = w.Handle(hctx, work)
			settled <- o
			return o.err
		})
	}()
	var out []outcome
	for len(out) < most && (len(out) == 0 || !f.terminal(out[len(out)-1])) {
		select {
		case o := <-settled:
			out = append(out, o)
		case <-time.After(failsafe):
			t.Fatalf("no delivery settled within %s, after %d", failsafe, len(out))
		}
	}
	cancel()
	<-stopped
	return out
}

func (f *workFixture) journal(t *testing.T, id string) []event.Event {
	t.Helper()
	return events(t, f.broker, id)
}

func (f *workFixture) awaitCheckpoint(ctx context.Context, id string, after uint64) {
	deadline := time.Now().Add(failsafe)
	for ctx.Err() == nil && time.Now().Before(deadline) {
		if j, _, err := f.root.Load(ctx, id); err == nil && j.Checkpoint >= after {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (f *workFixture) awaitCached(ctx context.Context, texts ...string) {
	keys := make([]string, len(texts))
	for i, text := range texts {
		keys[i] = docinfer.Key(f.pipeline.Profile().Embeddings, hash(text))
	}
	deadline := time.Now().Add(failsafe)
	for ctx.Err() == nil && time.Now().Before(deadline) {
		held, err := f.cache.Get(ctx, keys...)
		if err == nil && !slices.ContainsFunc(held, func(v []byte) bool { return v == nil }) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func decodeData[T any](t *testing.T, e event.Event) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(e.Data, &v); err != nil {
		t.Fatalf("%s data: %v", e.Type, err)
	}
	return v
}

func ofType(es []event.Event, typ string) []event.Event {
	var out []event.Event
	for _, e := range es {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

func causedBy(t *testing.T, e event.Event, want string) {
	t.Helper()
	if got := e.Extensions[client.ExtCausation]; got != want {
		t.Errorf("%s %s: causationid %q, want %q", e.Type, e.ID, got, want)
	}
}

func TestWorker_RunsASubmittedDocumentToCompleted(t *testing.T) {
	f := newWorkFixture(t)
	id := f.submit(t, served, messages(3), nil, true)

	out := f.deliver(t, f.worker(t), 1)
	if out[0].err != nil {
		t.Fatalf("Handle = %v, want the job acknowledged", out[0].err)
	}
	got, err := f.root.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.State != client.StateCompleted {
		t.Fatalf("GetJob state = %s, want completed", got.State)
	}

	es := f.journal(t, id)
	if types := types(es); types[0] != client.TypeQueued || types[1] != client.TypeStarted || types[len(types)-1] != client.TypeCompleted {
		t.Fatalf("events = %v, want queued, started, ..., completed", types)
	}
	queuedEvent, startedEvent := es[0], es[1]
	causedBy(t, startedEvent, queuedEvent.ID)
	s := decodeData[client.Started](t, startedEvent)
	want, _ := json.Marshal(f.pipeline.Profile())
	if gotProfile, _ := json.Marshal(s.Profile); s.Attempt != 1 || s.Replica != replica || !bytes.Equal(gotProfile, want) {
		t.Errorf("started = attempt %d, replica %q, profile %s; want attempt 1, %q, %s", s.Attempt, s.Replica, gotProfile, replica, want)
	}

	checkpoints := ofType(es, client.TypeCheckpoint)
	if len(checkpoints) == 0 {
		t.Fatal("no checkpoint appended")
	}
	var last uint64
	for _, c := range checkpoints {
		causedBy(t, c, startedEvent.ID)
		after := decodeData[job.Checkpoint](t, c).After
		if after <= last || after > 3 {
			t.Errorf("checkpoint after %d follows %d; want increasing within the 3 messages", after, last)
		}
		last = after
	}

	completed := es[len(es)-1]
	causedBy(t, completed, startedEvent.ID)
	m := decodeData[client.Manifest](t, completed)
	if want := tally(es); m.Batches == 0 || m.Batches != want.Batches || m.Chunks != want.Chunks || m.Digest != want.Digest {
		t.Errorf("manifest = %d batches, %d chunks, digest %s; want the tally of the batches appended, %+v", m.Batches, m.Chunks, m.Digest, want)
	}
	if len(m.Attempts) != 1 || m.Attempts[0].Done == nil {
		t.Fatalf("manifest attempts = %+v, want one carrying its Done", m.Attempts)
	}
	if d := m.Attempts[0].Done; d.Outputs == 0 || d.Parts[dispatch.Prepared] != 1 || d.Counts.Embedded == 0 {
		t.Errorf("the attempt's Done = %+v, want the input prepared with its outputs embedded", d)
	}
	if got.Manifest == nil || got.Manifest.Attempts[0].Done == nil {
		t.Errorf("GetJob manifest = %+v, want the completed event's", got.Manifest)
	}
}

func TestWorker_AnAttemptAppendsOnItsHeldFold(t *testing.T) {
	f := newWorkFixture(t)
	id := f.submit(t, served, messages(3), nil, true)
	r := &reads{Journal: f.broker}
	f.root = jobs.New(r, jobs.Options{})

	if err := f.handle(t, f.worker(t), id); err != nil {
		t.Fatalf("Handle = %v, want the job acknowledged", err)
	}
	es := f.journal(t, id)
	if len(ofType(es, client.TypeCheckpoint)) == 0 || es[len(es)-1].Type != client.TypeCompleted {
		t.Fatalf("events = %v, want checkpoints, then completed", types(es))
	}
	if !reflect.DeepEqual(r.afters, []uint64{0}) {
		t.Errorf("read from %v, want the load the attempt resolves on alone", r.afters)
	}
}

func tally(es []event.Event) client.Manifest {
	var t client.Tally
	for _, e := range ofType(es, client.TypeBatch) {
		var b docinfer.Batch
		if err := json.Unmarshal(e.Data, &b); err != nil {
			return client.Manifest{Digest: "undecodable batch " + e.ID}
		}
		t.Add(b.Digest(), len(b.Chunks))
	}
	return t.Manifest()
}

func index(es []event.Event, id string) int {
	return slices.IndexFunc(es, func(e event.Event) bool { return e.ID == id })
}

func TestWorker_EveryContentUpdateBecomesAnEventCausedByItsPart(t *testing.T) {
	f := newWorkFixture(t)
	f.world = map[string]string{"child.txt": "the child's text\nwarn inside", "grandchild.txt": "the grandchild's text"}
	f.world["child.txt"] += "\nfile grandchild.txt"
	id := f.enqueue(t, "warn careful\nfile child.txt\nthe input's text", client.Queued{Profile: served, Extract: echo, Document: echo}, true)

	out := f.deliver(t, f.worker(t), 1)
	if out[0].err != nil {
		t.Fatalf("Handle = %v, want the job acknowledged", out[0].err)
	}
	es := f.journal(t, id)
	startedEvent, completed := ofType(es, client.TypeStarted)[0], es[len(es)-1]
	if completed.Type != client.TypeCompleted {
		t.Fatalf("events = %v, want completed last", types(es))
	}

	parts := map[string]string{}
	var input string
	for _, e := range ofType(es, client.TypePart) {
		ev := decodeData[dispatch.Event](t, e)
		if ev.Output != nil || ev.Warning != nil {
			t.Errorf("part %s carries an output or a warning; want a part's own event", e.ID)
		}
		if _, ok := parts[ev.Part.ID]; ok {
			t.Errorf("part %s has two own events", ev.Part.ID)
		}
		parts[ev.Part.ID] = e.ID
		if ev.Part.Parent == "" {
			input = ev.Part.ID
		}
	}
	if len(parts) != 3 || input == "" {
		t.Fatalf("part events name %v, want the input, the child, and the grandchild", parts)
	}
	for _, e := range ofType(es, client.TypePart) {
		ev := decodeData[dispatch.Event](t, e)
		if ev.Part.Parent == "" {
			causedBy(t, e, startedEvent.ID)
		} else {
			causedBy(t, e, parts[ev.Part.Parent])
		}
	}

	late := 0
	for _, typ := range []string{client.TypeOutput, client.TypeWarning} {
		if len(ofType(es, typ)) == 0 {
			t.Errorf("events = %v, want a %s", types(es), typ)
		}
		for _, e := range ofType(es, typ) {
			ev := decodeData[dispatch.Event](t, e)
			if (typ == client.TypeOutput) != (ev.Output != nil) || (typ == client.TypeWarning) != (ev.Warning != nil) {
				t.Errorf("%s %s carries output %v, warning %v", typ, e.ID, ev.Output != nil, ev.Warning != nil)
			}
			causedBy(t, e, parts[ev.Part.ID])
			if index(es, e.ID) < index(es, parts[ev.Part.ID]) {
				late++
			}
		}
	}
	if late == 0 {
		t.Error("no output or warning precedes its part's own event; want the part's event to carry the ID they named")
	}

	inferences := ofType(es, client.TypeInference)
	if len(inferences) == 0 {
		t.Fatalf("events = %v, want inferences", types(es))
	}
	document := false
	for _, e := range inferences {
		inf := decodeData[docinfer.Inference](t, e)
		causedBy(t, e, parts[inf.Part])
		if inf.Scope == docinfer.ScopeDocument {
			document = inf.Part == input && index(es, e.ID) > index(es, parts[input])
		}
	}
	if !document {
		t.Error("no document inference names the input after its part's own event")
	}

	batches := ofType(es, client.TypeBatch)
	if len(batches) == 0 {
		t.Fatalf("events = %v, want batches", types(es))
	}
	for _, e := range batches {
		causedBy(t, e, startedEvent.ID)
		b := decodeData[docinfer.Batch](t, e)
		if e.Extensions[client.ExtBatchDigest] != b.Digest() || e.Extensions[client.ExtBatchChunks] != strconv.Itoa(len(b.Chunks)) {
			t.Errorf("batch %s: batchdigest %q, batchchunks %q; want %q, %d", e.ID, e.Extensions[client.ExtBatchDigest], e.Extensions[client.ExtBatchChunks], b.Digest(), len(b.Chunks))
		}
	}

	for _, e := range es {
		if e.Extensions[client.ExtCorrelation] != id || e.Extensions[client.ExtLayer] == "" || e.Extensions[client.ExtSequence] == "" || e.DataSchema == "" {
			t.Errorf("%s %s: extensions %v, dataschema %q; want the stamp's", e.Type, e.ID, e.Extensions, e.DataSchema)
		}
	}

	m := decodeData[client.Manifest](t, completed)
	if want := tally(es); m.Batches != want.Batches || m.Chunks != want.Chunks || m.Digest != want.Digest {
		t.Errorf("manifest = %d batches, %d chunks, digest %s; want the tally of the batches appended, %+v", m.Batches, m.Chunks, m.Digest, want)
	}
	d := m.Attempts[0].Done
	counted := 0
	for _, n := range d.Parts {
		counted += n
	}
	if counted != len(parts) || d.Outputs != len(ofType(es, client.TypeOutput)) {
		t.Errorf("Done counts %d parts, %d outputs; events hold %d parts, %d outputs", counted, d.Outputs, len(parts), len(ofType(es, client.TypeOutput)))
	}
	for _, e := range es {
		switch e.Type {
		case client.TypeQueued, client.TypeStarted, client.TypePart, client.TypeOutput, client.TypeWarning,
			client.TypeInference, client.TypeBatch, client.TypeCompleted:
		default:
			t.Errorf("the run appended %s; want content events, started, and completed alone", e.Type)
		}
	}
}

func TestWorker_ACausationCanNameAPartEventItsAttemptNeverAppended(t *testing.T) {
	f := newWorkFixture(t)
	var failed atomic.Bool
	f.content.fail = func(sha string) error {
		if sha != hash("message 2") || !failed.CompareAndSwap(false, true) {
			return nil
		}
		return &fs.PathError{Op: "write", Path: "/work/spool", Err: syscall.ENOSPC}
	}
	id := f.submit(t, served, messages(2), nil, true)

	out := f.deliver(t, f.worker(t), 5)
	if len(out) != 2 || out[0].err == nil || out[1].err != nil {
		t.Fatalf("outcomes = %+v, want a failed attempt, then a completed one", out)
	}
	es := f.journal(t, id)
	starts := ofType(es, client.TypeStarted)
	first := es[index(es, starts[0].ID):index(es, starts[1].ID)]
	if len(ofType(first, client.TypePart)) != 0 {
		t.Fatalf("the first attempt's events = %v, want it to end before the input's own event", types(first))
	}
	outputs := ofType(first, client.TypeOutput)
	if len(outputs) == 0 {
		t.Fatalf("the first attempt's events = %v, want its outputs", types(first))
	}
	named := outputs[0].Extensions[client.ExtCausation]
	for _, e := range outputs {
		causedBy(t, e, named)
	}
	if named == "" || index(es, named) >= 0 {
		t.Errorf("the first attempt's outputs name %q; want an ID no event of the job carries", named)
	}

	second := following(es, starts[1].ID)
	input := ofType(second, client.TypePart)
	if len(input) != 1 {
		t.Fatalf("the second attempt's events = %v, want the input's own event", types(second))
	}
	if input[0].ID == named {
		t.Error("the second attempt's input event carries the first attempt's ID; want one minted per attempt")
	}
	causedBy(t, input[0], starts[1].ID)
	for _, e := range ofType(second, client.TypeOutput) {
		causedBy(t, e, input[0].ID)
	}
}

func TestWorker_AnEndedJobIsAcknowledgedAndNothingAppended(t *testing.T) {
	f := newWorkFixture(t)
	id := f.submit(t, served, messages(1), nil, true)
	if err := f.root.Cancel(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	before := len(f.journal(t, id))

	out := f.deliver(t, f.worker(t), 1)
	if out[0].err != nil {
		t.Errorf("Handle = %v, want the job acknowledged", out[0].err)
	}
	if after := f.journal(t, id); len(after) != before {
		t.Errorf("events = %v, want the %d before the delivery alone", types(after), before)
	}
	if asked := f.resolver.asked(); len(asked) != 0 {
		t.Errorf("resolved %v, want no resolution for an ended job", asked)
	}
}

func TestWorker_ACancelRequestedJobIsCancelledWithoutStarting(t *testing.T) {
	f := newWorkFixture(t)
	id := f.submit(t, served, messages(1), nil, true)
	mustAppend(t, f.root, id, started(t, 1))
	if err := f.root.Cancel(t.Context(), id); err != nil {
		t.Fatal(err)
	}

	out := f.deliver(t, f.worker(t), 1)
	if out[0].err != nil {
		t.Errorf("Handle = %v, want the job acknowledged", out[0].err)
	}
	es := f.journal(t, id)
	want := []string{client.TypeQueued, client.TypeStarted, client.TypeCancelRequested, client.TypeCancelled}
	if !slices.Equal(types(es), want) {
		t.Fatalf("events = %v, want %v", types(es), want)
	}
	causedBy(t, es[3], es[2].ID)
	if asked := f.resolver.asked(); len(asked) != 0 {
		t.Errorf("resolved %v, want no resolution for a job whose cancellation is requested", asked)
	}
}

func TestWorker_StartedCarriesTheResolvedProfile(t *testing.T) {
	f := newWorkFixture(t)
	id := f.submit(t, served, messages(1), nil, true)
	w := f.worker(t)
	res := f.resolver.served[served]
	res.Profile.Vision = &docinfer.Identity{Capability: docinfer.CapabilityVision, Model: "org/vision-1", Settings: `{"prompt":"Describe the image tersely."}`}
	f.resolver.served[served] = res

	out := f.deliver(t, w, 1)
	if out[0].err != nil {
		t.Fatalf("Handle = %v, want the job acknowledged", out[0].err)
	}
	if asked := f.resolver.asked(); !slices.Equal(asked, []string{served}) {
		t.Errorf("resolved %v, want the job's profile once", asked)
	}
	s := decodeData[client.Started](t, f.journal(t, id)[1])
	want, _ := json.Marshal(res.Profile)
	if got, _ := json.Marshal(s.Profile); !bytes.Equal(got, want) {
		t.Errorf("started profile = %s, want the resolved %s", got, want)
	}
}

func TestWorker_AFailedResolutionFailsTheAttemptAsTransientAppendingNothing(t *testing.T) {
	f := newWorkFixture(t)
	id := f.submit(t, served, messages(1), nil, true)
	w := f.worker(t)
	refused := errors.New("the prompts are unreadable")
	f.resolver.err = refused

	out := f.deliver(t, w, 1)
	if err := out[0].err; !errors.Is(err, refused) || event.IsPermanent(err) || errors.Is(err, jobs.ErrUnserved) {
		t.Errorf("Handle = %v, want the resolution's error as transient", err)
	}
	if es := f.journal(t, id); !slices.Equal(types(es), []string{client.TypeQueued}) {
		t.Errorf("events = %v, want queued alone", types(es))
	}
}

func TestWorker_AnUnservedProfileFailsTheAttemptAsTransientAppendingNothing(t *testing.T) {
	f := newWorkFixture(t)
	id := f.submit(t, "other@1", messages(1), nil, true)

	out := f.deliver(t, f.worker(t), 1)
	err := out[0].err
	if !errors.Is(err, jobs.ErrUnserved) || event.IsPermanent(err) {
		t.Errorf("Handle = %v, want a transient ErrUnserved", err)
	}
	if es := f.journal(t, id); !slices.Equal(types(es), []string{client.TypeQueued}) {
		t.Errorf("events = %v, want queued alone", types(es))
	}
}

func TestWorker_ARedeliveryResumesFromTheLastCheckpointReplayingTheCache(t *testing.T) {
	f := newWorkFixture(t)
	var id string
	var failed atomic.Bool
	f.refuse = func(ctx context.Context, text string) aitest.Reply {
		if text != "message 5" || failed.Load() {
			return nil
		}
		f.awaitCheckpoint(ctx, id, 4)
		f.awaitCached(ctx, "message 6")
		failed.Store(true)
		return aitest.ErrorReply{Status: http.StatusServiceUnavailable, Message: "busy"}
	}
	id = f.submit(t, served, messages(6), nil, true)

	out := f.deliver(t, f.worker(t), 5)
	if len(out) != 2 || out[0].err == nil || out[1].err != nil {
		t.Fatalf("outcomes = %+v, want a failed attempt, then a completed one", out)
	}
	es := f.journal(t, id)
	starts := ofType(es, client.TypeStarted)
	if len(starts) != 2 {
		t.Fatalf("events = %v, want two attempts", types(es))
	}
	var resumed uint64
	for _, e := range es {
		if e.Type == client.TypeStarted && e.ID == starts[1].ID {
			break
		}
		if e.Type == client.TypeCheckpoint {
			resumed = decodeData[job.Checkpoint](t, e).After
		}
	}
	if resumed != 4 {
		t.Fatalf("the first attempt's last checkpoint is after %d, want 4", resumed)
	}

	if !slices.Contains(f.embeddings()[:out[1].embeddings], embedding{text: "message 6", ok: true}) {
		t.Fatal("the first attempt never embedded message 6")
	}
	for _, e := range f.embeddings()[out[1].embeddings:] {
		if e.text == "message 6" {
			t.Error("the redelivery embedded message 6 again; want it replayed from the cache")
		}
	}
	if got := es[len(es)-1]; got.Type != client.TypeCompleted {
		t.Fatalf("the last event is %s, want completed", got.Type)
	} else {
		causedBy(t, got, starts[1].ID)
		m := decodeData[client.Manifest](t, got)
		if len(m.Attempts) != 2 || m.Attempts[0].Done != nil || m.Attempts[1].Done == nil {
			t.Fatalf("manifest attempts = %+v, want the second alone carrying a Done", m.Attempts)
		}
		if outputs := m.Attempts[1].Done.Outputs; outputs != 2 {
			t.Errorf("the redelivery read %d outputs, want messages 5 and 6 alone, resumed after message 4", outputs)
		}
	}
}

func TestWorker_AJobWithADocumentExtractRestartsFromTheBeginning(t *testing.T) {
	f := newWorkFixture(t)
	var failed atomic.Bool
	f.refuse = func(ctx context.Context, text string) aitest.Reply {
		if text != "message 3" || failed.Load() {
			return nil
		}
		f.awaitCached(ctx, "message 1", "message 2")
		failed.Store(true)
		return aitest.ErrorReply{Status: http.StatusServiceUnavailable, Message: "busy"}
	}
	id := f.submit(t, served, messages(3), echo, true)

	out := f.deliver(t, f.worker(t), 5)
	if len(out) != 2 || out[0].err == nil || out[1].err != nil {
		t.Fatalf("outcomes = %+v, want a failed attempt, then a completed one", out)
	}
	es := f.journal(t, id)
	if cps := ofType(es, client.TypeCheckpoint); len(cps) != 0 {
		t.Errorf("%d checkpoints appended; a run with a document extract yields none", len(cps))
	}
	first := f.embeddings()[:out[1].embeddings]
	if !slices.Contains(first, embedding{text: "message 1", ok: true}) || !slices.Contains(first, embedding{text: "message 2", ok: true}) {
		t.Fatal("the first attempt never embedded messages 1 and 2")
	}
	for _, e := range f.embeddings()[out[1].embeddings:] {
		if e.text == "message 1" || e.text == "message 2" {
			t.Errorf("the redelivery embedded %q again; want it replayed from the cache", e.text)
		}
	}
	completed := es[len(es)-1]
	if completed.Type != client.TypeCompleted {
		t.Fatalf("the last event is %s, want completed", completed.Type)
	}
	m := decodeData[client.Manifest](t, completed)
	if d := m.Attempts[len(m.Attempts)-1].Done; d == nil || d.Outputs != 4 {
		t.Errorf("the redelivery's Done = %+v, want the lines output and all 3 messages, read from the beginning", d)
	}
}

func TestWorker_FinalComesFromTheWorkersLastDelivery(t *testing.T) {
	f := newWorkFixture(t)
	f.group.MaxDeliver = 2
	f.refuse = func(_ context.Context, text string) aitest.Reply {
		if text != "message 2" {
			return nil
		}
		return aitest.ErrorReply{Status: http.StatusInternalServerError, Message: "broken"}
	}
	id := f.submit(t, served, messages(2), nil, true)

	out := f.deliver(t, f.worker(t), 2)
	if len(out) != 2 || out[0].err == nil || out[1].err != nil {
		t.Fatalf("outcomes = %+v, want the first attempt to stop on the failure and the final one to complete past it", out)
	}
	if got := types(f.journal(t, id)); got[len(got)-1] != client.TypeCompleted {
		t.Errorf("events = %v, want completed last", got)
	}
}

func TestWorker_APermanentErrorReturnsAsPermanent(t *testing.T) {
	f := newWorkFixture(t)
	f.refuse = func(context.Context, string) aitest.Reply {
		return aitest.ErrorReply{Status: http.StatusNotFound, Message: "no such model"}
	}
	id := f.submit(t, served, messages(1), nil, true)

	out := f.deliver(t, f.worker(t), 5)
	if len(out) != 1 || !event.IsPermanent(out[0].err) {
		t.Fatalf("outcomes = %+v, want one permanent error", out)
	}
	if es := f.journal(t, id); len(ofType(es, client.TypeAttemptFailed)) != 0 {
		t.Errorf("events = %v, want no attempt.failed", types(es))
	}
}

func TestWorker_AMissingInputReturnsAsPermanent(t *testing.T) {
	f := newWorkFixture(t)
	id := f.submit(t, served, messages(1), nil, false)

	out := f.deliver(t, f.worker(t), 5)
	if len(out) != 1 || !event.IsPermanent(out[0].err) || !errors.Is(out[0].err, jobs.ErrInputMissing) {
		t.Fatalf("outcomes = %+v, want one permanent ErrInputMissing", out)
	}
	if es := f.journal(t, id); !slices.Equal(types(es), []string{client.TypeQueued, client.TypeStarted}) {
		t.Errorf("events = %v, want queued and started alone", types(es))
	}
}

func TestWorker_AFullDiskFailsTheAttemptAsTransient(t *testing.T) {
	f := newWorkFixture(t)
	var full atomic.Bool
	full.Store(true)
	f.content.fail = func(sha string) error {
		if sha != hash("message 2") || !full.CompareAndSwap(true, false) {
			return nil
		}
		return &fs.PathError{Op: "write", Path: "/work/spool", Err: syscall.ENOSPC}
	}
	id := f.submit(t, served, messages(2), nil, true)

	out := f.deliver(t, f.worker(t), 5)
	if len(out) != 2 || !errors.Is(out[0].err, syscall.ENOSPC) || event.IsPermanent(out[0].err) || out[1].err != nil {
		t.Fatalf("outcomes = %+v, want a transient ENOSPC, then the job completed", out)
	}
	es := f.journal(t, id)
	failures := ofType(es, client.TypeAttemptFailed)
	if len(failures) != 1 {
		t.Fatalf("events = %v, want one attempt.failed", types(es))
	}
	causedBy(t, failures[0], ofType(es, client.TypeStarted)[0].ID)
	if d := decodeData[client.AttemptFailed](t, failures[0]); d.Attempt != 1 || !strings.Contains(d.Error, syscall.ENOSPC.Error()) {
		t.Errorf("attempt.failed = %+v, want attempt 1 with the full disk's error", d)
	}
}

func TestWorker_ADrainWithDeliveriesLeftAppendsAttemptFailed(t *testing.T) {
	f := newWorkFixture(t)
	arrived := make(chan struct{})
	var once sync.Once
	f.refuse = func(ctx context.Context, text string) aitest.Reply {
		if text != "message 2" {
			return nil
		}
		once.Do(func() { close(arrived) })
		<-ctx.Done()
		return aitest.ErrorReply{Status: http.StatusServiceUnavailable}
	}
	id := f.submit(t, served, messages(2), nil, true)
	w := f.worker(t)

	src, err := f.queue.Subscribe(f.group, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, drain := context.WithCancel(t.Context())
	var handled error
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = src.Receive(ctx, func(hctx context.Context, e event.Event) error {
			var work jobs.Work
			if err := json.Unmarshal(e.Data, &work); err != nil {
				return event.Permanent(err)
			}
			handled = w.Handle(hctx, work)
			return handled
		})
	}()
	select {
	case <-arrived:
	case <-time.After(failsafe):
		t.Fatal("the run never reached message 2")
	}
	drain()
	<-stopped

	if handled == nil || event.IsPermanent(handled) {
		t.Fatalf("Handle = %v, want a transient error", handled)
	}
	es := f.journal(t, id)
	failures := ofType(es, client.TypeAttemptFailed)
	if len(failures) != 1 {
		t.Fatalf("events = %v, want one attempt.failed appended after the delivery's context ended", types(es))
	}
	if d := decodeData[client.AttemptFailed](t, failures[0]); d.Attempt != 1 || !strings.Contains(d.Error, context.Canceled.Error()) {
		t.Errorf("attempt.failed = %+v, want attempt 1 with the ended context's error", d)
	}
}

func TestWorker_TheLastDeliveryAppendsNoAttemptFailed(t *testing.T) {
	f := newWorkFixture(t)
	f.group.MaxDeliver = 1
	f.refuse = func(context.Context, string) aitest.Reply {
		return aitest.ErrorReply{Status: http.StatusServiceUnavailable, Message: "busy"}
	}
	id := f.submit(t, served, messages(1), nil, true)

	out := f.deliver(t, f.worker(t), 1)
	if out[0].err == nil || event.IsPermanent(out[0].err) {
		t.Fatalf("Handle = %v, want a transient error", out[0].err)
	}
	if es := f.journal(t, id); len(ofType(es, client.TypeAttemptFailed)) != 0 || es[len(es)-1].Type == client.TypeCompleted {
		t.Errorf("events = %v, want neither attempt.failed nor completed", types(es))
	}
}

func TestWorker_UnknownJobsAreRefusedAsPermanent(t *testing.T) {
	f := newWorkFixture(t)
	w := f.worker(t)
	for _, id := range []string{jobID(), "not-a-uuid"} {
		if err := w.Handle(t.Context(), jobs.Work{Job: id}); !event.IsPermanent(err) {
			t.Errorf("Handle(%s) = %v, want a permanent error", id, err)
		}
	}
}

type followMode int

const (
	followLive followMode = iota
	followSilent
	followEnds
)

type fencingJournal struct {
	*memory.Broker
	mode   followMode
	inject func(e event.Event)

	mu      sync.Mutex
	follows int
	active  int
}

func (j *fencingJournal) Append(ctx context.Context, subject string, expect uint64, e event.Event) (uint64, error) {
	if j.inject != nil {
		j.inject(e)
	}
	return j.Broker.Append(ctx, subject, expect, e)
}

func (j *fencingJournal) Follow(ctx context.Context, subject string, after uint64, opts messaging.FollowOptions) iter.Seq2[messaging.Entry, error] {
	return func(yield func(messaging.Entry, error) bool) {
		j.mu.Lock()
		j.follows++
		j.active++
		j.mu.Unlock()
		defer func() {
			j.mu.Lock()
			j.active--
			j.mu.Unlock()
		}()
		if !opts.HeadersOnly {
			yield(messaging.Entry{}, errors.New("the fence follows headers only"))
			return
		}
		switch j.mode {
		case followSilent:
			<-ctx.Done()
		case followLive:
			for entry, err := range j.Broker.Follow(ctx, subject, after, opts) {
				if !yield(entry, err) {
					return
				}
			}
		}
	}
}

func (j *fencingJournal) counts() (follows, active int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.follows, j.active
}

func newFencingFixture(t *testing.T, mode followMode) (*workFixture, *fencingJournal) {
	t.Helper()
	f := newWorkFixture(t)
	j := &fencingJournal{Broker: f.broker, mode: mode}
	f.root = jobs.New(j, jobs.Options{})
	return f, j
}

func (f *workFixture) handle(t *testing.T, w *jobs.Worker, id string) error {
	t.Helper()
	ctx := messaging.WithAttempt(t.Context(), 1)
	result := make(chan error, 1)
	go func() { result <- w.Handle(ctx, jobs.Work{Job: id}) }()
	select {
	case err := <-result:
		return err
	case <-time.After(failsafe):
		t.Fatalf("Handle did not return within %s", failsafe)
		return nil
	}
}

func noLeak(t *testing.T, j *fencingJournal) {
	t.Helper()
	if follows, active := j.counts(); follows != 1 || active != 0 {
		t.Errorf("follows = %d, %d still active after Handle returned; want one, ended", follows, active)
	}
}

func following(es []event.Event, id string) []event.Event {
	for i, e := range es {
		if e.ID == id {
			return es[i+1:]
		}
	}
	return nil
}

func TestWorker_ACancelDuringTheRunEndsItCancelled(t *testing.T) {
	f, j := newFencingFixture(t, followLive)
	var id string
	var stopped atomic.Bool
	f.refuse = func(ctx context.Context, text string) aitest.Reply {
		if text != "message 2" {
			return nil
		}
		if err := jobs.New(f.broker, jobs.Options{}).Cancel(ctx, id); err != nil {
			t.Errorf("CancelJob: %v", err)
		}
		select {
		case <-ctx.Done():
			stopped.Store(true)
		case <-time.After(failsafe):
		}
		return aitest.ErrorReply{Status: http.StatusServiceUnavailable}
	}
	id = f.submit(t, served, messages(3), nil, true)

	if err := f.handle(t, f.worker(t), id); err != nil {
		t.Fatalf("Handle = %v, want the job acknowledged", err)
	}
	if !stopped.Load() {
		t.Error("the run went on past the cancellation; want it ended")
	}
	got, err := f.root.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != client.StateCancelled {
		t.Errorf("GetJob state = %s, want cancelled", got.State)
	}
	es := f.journal(t, id)
	requests, cancels := ofType(es, client.TypeCancelRequested), ofType(es, client.TypeCancelled)
	if len(requests) != 1 || len(cancels) != 1 || es[len(es)-1].Type != client.TypeCancelled {
		t.Fatalf("events = %v, want one cancel_requested, then cancelled last", types(es))
	}
	causedBy(t, cancels[0], requests[0].ID)
	if failures := ofType(es, client.TypeAttemptFailed); len(failures) != 0 {
		t.Errorf("events = %v, want no attempt.failed", types(es))
	}
	noLeak(t, j)
}

func TestWorker_ANewerStartedEndsTheRunAppendingNothing(t *testing.T) {
	f, j := newFencingFixture(t, followLive)
	var id string
	var stopped atomic.Bool
	newer := make(chan string, 1)
	f.refuse = func(ctx context.Context, text string) aitest.Reply {
		if text != "message 2" {
			return nil
		}
		a, err := jobs.New(f.broker, jobs.Options{}).Append(ctx, id, func(jobs.Job) (event.Event, error) { return started(t, 2), nil })
		if err != nil {
			t.Errorf("Append started: %v", err)
		}
		newer <- a.Event.ID
		select {
		case <-ctx.Done():
			stopped.Store(true)
		case <-time.After(failsafe):
		}
		return aitest.ErrorReply{Status: http.StatusServiceUnavailable}
	}
	id = f.submit(t, served, messages(3), nil, true)

	if err := f.handle(t, f.worker(t), id); err != nil {
		t.Fatalf("Handle = %v, want the job acknowledged", err)
	}
	if !stopped.Load() {
		t.Error("the run went on past the newer started; want it ended")
	}
	es := f.journal(t, id)
	if rest := following(es, <-newer); len(rest) != 0 {
		t.Errorf("events after the newer started = %v, want none", types(rest))
	}
	noLeak(t, j)
}

func TestWorker_ARefusedAppendReDecidesFromTheStoredJob(t *testing.T) {
	for _, tc := range []struct {
		name     string
		at       string
		cancel   bool
		appended string
	}{
		{"cancel at a checkpoint", client.TypeCheckpoint, true, client.TypeCancelled},
		{"cancel at completed", client.TypeCompleted, true, client.TypeCancelled},
		{"newer started at a checkpoint", client.TypeCheckpoint, false, ""},
		{"newer started at completed", client.TypeCompleted, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, j := newFencingFixture(t, followSilent)
			id := f.submit(t, served, messages(3), nil, true)
			other := jobs.New(f.broker, jobs.Options{})
			var landed event.Event
			var once sync.Once
			j.inject = func(e event.Event) {
				if e.Type != tc.at {
					return
				}
				once.Do(func() {
					if tc.cancel {
						if err := other.Cancel(context.Background(), id); err != nil {
							t.Errorf("CancelJob: %v", err)
						}
						landed = ofType(f.journal(t, id), client.TypeCancelRequested)[0]
						return
					}
					a, err := other.Append(context.Background(), id, func(jobs.Job) (event.Event, error) { return started(t, 2), nil })
					if err != nil {
						t.Errorf("Append started: %v", err)
					}
					landed = a.Event
				})
			}

			if err := f.handle(t, f.worker(t), id); err != nil {
				t.Fatalf("Handle = %v, want the job acknowledged", err)
			}
			rest := following(f.journal(t, id), landed.ID)
			if tc.appended == "" {
				if len(rest) != 0 {
					t.Errorf("events after the newer started = %v, want none", types(rest))
				}
			} else {
				if len(rest) != 1 || rest[0].Type != tc.appended {
					t.Fatalf("events after the cancel_requested = %v, want %s alone", types(rest), tc.appended)
				}
				causedBy(t, rest[0], landed.ID)
			}
			noLeak(t, j)
		})
	}
}

func TestWorker_AFollowThatEndsOrFallsSilentLeavesTheRunGoing(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode followMode
	}{
		{"ended", followEnds},
		{"silent", followSilent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, j := newFencingFixture(t, tc.mode)
			id := f.submit(t, served, messages(3), nil, true)

			if err := f.handle(t, f.worker(t), id); err != nil {
				t.Fatalf("Handle = %v, want the job acknowledged", err)
			}
			if es := f.journal(t, id); es[len(es)-1].Type != client.TypeCompleted {
				t.Errorf("events = %v, want completed last", types(es))
			}
			noLeak(t, j)
		})
	}
}

const deadSubject = "bunrei.work.dead"

func deadLettered(ctx context.Context, attempts int, lastErr string) context.Context {
	return messaging.WithDeadLetter(ctx, messaging.DeadLetter{Attempts: attempts, Errored: lastErr != "", Err: lastErr})
}

func failedOf(t *testing.T, es []event.Event) event.Event {
	t.Helper()
	failed := ofType(es, client.TypeFailed)
	if len(failed) != 1 || es[len(es)-1].Type != client.TypeFailed {
		t.Fatalf("events = %v, want failed appended last, once", types(es))
	}
	return failed[0]
}

func TestDeadLetters_FailsTheJobCausedByItsLastStarted(t *testing.T) {
	f := newWorkFixture(t)
	id := f.submit(t, served, messages(1), nil, true)
	mustAppend(t, f.root, id, started(t, 1))
	mustAppend(t, f.root, id, event.Event{Type: client.TypeAttemptFailed, Data: data(t, client.AttemptFailed{Attempt: 1, Error: "busy"})})
	last := mustAppend(t, f.root, id, started(t, 2))

	err := jobs.NewDeadLetters(f.root).Handle(deadLettered(t.Context(), 2, "embeddings: timeout"), jobs.Work{Job: id})
	if err != nil {
		t.Fatalf("Handle = %v, want the dead letter acknowledged", err)
	}
	failed := failedOf(t, f.journal(t, id))
	causedBy(t, failed, last.Event.ID)
	if d := decodeData[client.Failed](t, failed); d.Attempt != 2 || d.Error != "embeddings: timeout" {
		t.Errorf("failed = %+v, want attempt 2 with the dead letter's last error", d)
	}
	got, err := f.root.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.State != client.StateFailed || got.Error != "embeddings: timeout" {
		t.Errorf("GetJob = %s, %q; want failed with the last error", got.State, got.Error)
	}
}

func TestDeadLetters_AJobThatNeverStartedFailsWithNoCausation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		lastErr string
		want    string
	}{
		{"an errored last attempt", "the replica doesn't serve the job's profile", "the replica doesn't serve the job's profile"},
		{"a last attempt with no outcome", "", "the job's last attempt ended with no outcome"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newWorkFixture(t)
			id := f.submit(t, "other@1", messages(1), nil, true)

			if err := jobs.NewDeadLetters(f.root).Handle(deadLettered(t.Context(), 5, tc.lastErr), jobs.Work{Job: id}); err != nil {
				t.Fatalf("Handle = %v, want the dead letter acknowledged", err)
			}
			failed := failedOf(t, f.journal(t, id))
			if cause, ok := failed.Extensions[client.ExtCausation]; ok {
				t.Errorf("failed causationid = %q, want none", cause)
			}
			if d := decodeData[client.Failed](t, failed); d.Attempt != 5 || d.Error != tc.want {
				t.Errorf("failed = %+v, want attempt 5 with %q", d, tc.want)
			}
		})
	}
}

func TestDeadLetters_AnEndedJobIsAcknowledgedAndNothingAppended(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  func(t *testing.T, root *jobs.Service, id string)
	}{
		{"completed", func(t *testing.T, root *jobs.Service, id string) {
			mustAppend(t, root, id, started(t, 1))
			mustAppend(t, root, id, event.Event{Type: client.TypeCompleted, Data: data(t, client.Manifest{})})
		}},
		{"failed", func(t *testing.T, root *jobs.Service, id string) {
			mustAppend(t, root, id, event.Event{Type: client.TypeFailed, Data: data(t, client.Failed{Attempt: 5, Error: "busy"})})
		}},
		{"cancelled", func(t *testing.T, root *jobs.Service, id string) {
			if err := root.Cancel(t.Context(), id); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newWorkFixture(t)
			id := f.submit(t, served, messages(1), nil, true)
			tc.end(t, f.root, id)
			before := f.journal(t, id)

			if err := jobs.NewDeadLetters(f.root).Handle(deadLettered(t.Context(), 5, "busy"), jobs.Work{Job: id}); err != nil {
				t.Errorf("Handle = %v, want the dead letter acknowledged", err)
			}
			if after := f.journal(t, id); len(after) != len(before) {
				t.Errorf("events = %v, want the %d before the dead letter alone", types(after), len(before))
			}
		})
	}
}

func TestDeadLetters_ARefusedAppendReDecidesFromTheStoredJob(t *testing.T) {
	for _, tc := range []struct {
		name   string
		landed func(t *testing.T) event.Event
		failed bool
	}{
		{"a newer started", func(t *testing.T) event.Event { return started(t, 2) }, true},
		{"completed", func(t *testing.T) event.Event {
			return event.Event{Type: client.TypeCompleted, Data: data(t, client.Manifest{})}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, j := newFencingFixture(t, followLive)
			id := f.submit(t, served, messages(1), nil, true)
			mustAppend(t, f.root, id, started(t, 1))
			other := jobs.New(f.broker, jobs.Options{})
			var landed event.Event
			var once sync.Once
			j.inject = func(e event.Event) {
				if e.Type != client.TypeFailed {
					return
				}
				once.Do(func() { landed = mustAppend(t, other, id, tc.landed(t)).Event })
			}

			if err := jobs.NewDeadLetters(f.root).Handle(deadLettered(t.Context(), 1, "busy"), jobs.Work{Job: id}); err != nil {
				t.Fatalf("Handle = %v, want the dead letter acknowledged", err)
			}
			rest := following(f.journal(t, id), landed.ID)
			if !tc.failed {
				if len(rest) != 0 {
					t.Errorf("events after completed = %v, want none", types(rest))
				}
				return
			}
			if len(rest) != 1 || rest[0].Type != client.TypeFailed {
				t.Fatalf("events after the newer started = %v, want failed alone", types(rest))
			}
			causedBy(t, rest[0], landed.ID)
		})
	}
}

type brokenJournal struct {
	*memory.Broker
	appends atomic.Int32
}

func (j *brokenJournal) Append(context.Context, string, uint64, event.Event) (uint64, error) {
	j.appends.Add(1)
	return 0, errors.New("the stream is unreachable")
}

func TestDeadLetters_RefusesAsPermanentOrReturnsAsTransient(t *testing.T) {
	f := newWorkFixture(t)
	id := f.submit(t, served, messages(1), nil, true)
	d := jobs.NewDeadLetters(f.root)

	for name, work := range map[string]jobs.Work{"no events": {Job: jobID()}, "no UUID": {Job: "not-a-uuid"}} {
		if err := d.Handle(deadLettered(t.Context(), 5, "busy"), work); !event.IsPermanent(err) {
			t.Errorf("Handle of a job with %s = %v, want a permanent error", name, err)
		}
	}
	if err := d.Handle(t.Context(), jobs.Work{Job: id}); !event.IsPermanent(err) {
		t.Errorf("Handle with no dead letter = %v, want a permanent error", err)
	}

	broken := &brokenJournal{Broker: f.broker}
	err := jobs.NewDeadLetters(jobs.New(broken, jobs.Options{})).Handle(deadLettered(t.Context(), 5, "busy"), jobs.Work{Job: id})
	if err == nil || event.IsPermanent(err) {
		t.Errorf("Handle over an unreachable stream = %v, want a transient error", err)
	}
	if broken.appends.Load() == 0 {
		t.Error("Handle never tried the append")
	}
	if es := f.journal(t, id); len(ofType(es, client.TypeFailed)) != 0 {
		t.Errorf("events = %v, want no failed", types(es))
	}
}

func (f *workFixture) deadLetter(t *testing.T, w *jobs.Worker, d *jobs.DeadLetters) ([]outcome, error) {
	t.Helper()
	dead := messaging.Worker{Name: "work-dead", Subject: deadSubject, MaxDeliver: 10, AckWait: time.Second, DeadLetter: deadSubject + ".parked"}
	ctx, cancel := context.WithCancel(t.Context())
	var mu sync.Mutex
	var out []outcome
	settled := make(chan error, 1)
	var running sync.WaitGroup
	for _, group := range []messaging.Worker{f.group, dead} {
		src, err := f.queue.Subscribe(group, nil)
		if err != nil {
			t.Fatal(err)
		}
		running.Go(func() {
			_ = src.Receive(ctx, func(hctx context.Context, e event.Event) error {
				var work jobs.Work
				if err := json.Unmarshal(e.Data, &work); err != nil {
					return event.Permanent(err)
				}
				if group.Subject == dead.Subject {
					err := d.Handle(hctx, work)
					settled <- err
					return err
				}
				o := outcome{attempt: messaging.Attempt(hctx)}
				o.err = w.Handle(hctx, work)
				mu.Lock()
				out = append(out, o)
				mu.Unlock()
				return o.err
			})
		})
	}
	var err error
	select {
	case err = <-settled:
	case <-time.After(failsafe):
		t.Fatalf("no dead letter settled within %s", failsafe)
	}
	cancel()
	running.Wait()
	return out, err
}

func TestDeadLetters_APermanentlyFailingJobReachesFailedCausedByItsStarted(t *testing.T) {
	for _, tc := range []struct {
		name   string
		refuse bool
		stage  bool
	}{
		{"a 404 from the gateway", true, true},
		{"a missing staged input", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newWorkFixture(t)
			if tc.refuse {
				f.refuse = func(context.Context, string) aitest.Reply {
					return aitest.ErrorReply{Status: http.StatusNotFound, Message: "no such model"}
				}
			}
			id := f.submit(t, served, messages(1), nil, tc.stage)

			out, err := f.deadLetter(t, f.worker(t), jobs.NewDeadLetters(f.root))
			if len(out) != 1 || !event.IsPermanent(out[0].err) {
				t.Fatalf("outcomes = %+v, want one permanent error", out)
			}
			if err != nil {
				t.Fatalf("Handle = %v, want the dead letter acknowledged", err)
			}

			got, err := f.root.Get(t.Context(), id)
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			if got.State != client.StateFailed || got.Error != out[0].err.Error() {
				t.Errorf("GetJob = %s, %q; want failed with %q", got.State, got.Error, out[0].err)
			}
			es := f.journal(t, id)
			failed := failedOf(t, es)
			causedBy(t, failed, ofType(es, client.TypeStarted)[0].ID)
			if d := decodeData[client.Failed](t, failed); d.Attempt != 1 {
				t.Errorf("failed attempt = %d, want 1", d.Attempt)
			}
		})
	}
}

func TestDeadLetters_AJobWhoseProfileWasNeverServedReachesFailedWithNoCausation(t *testing.T) {
	f := newWorkFixture(t)
	f.group.MaxDeliver = 2
	id := f.submit(t, "other@1", messages(1), nil, true)

	out, err := f.deadLetter(t, f.worker(t), jobs.NewDeadLetters(f.root))
	if len(out) != 2 || !errors.Is(out[1].err, jobs.ErrUnserved) {
		t.Fatalf("outcomes = %+v, want ErrUnserved on both deliveries", out)
	}
	if err != nil {
		t.Fatalf("Handle = %v, want the dead letter acknowledged", err)
	}

	got, err := f.root.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.State != client.StateFailed {
		t.Errorf("GetJob state = %s, want failed", got.State)
	}
	es := f.journal(t, id)
	if want := []string{client.TypeQueued, client.TypeFailed}; !slices.Equal(types(es), want) {
		t.Fatalf("events = %v, want %v", types(es), want)
	}
	if cause, ok := es[1].Extensions[client.ExtCausation]; ok {
		t.Errorf("failed causationid = %q, want none", cause)
	}
	if d := decodeData[client.Failed](t, es[1]); d.Attempt != 2 || !strings.Contains(d.Error, jobs.ErrUnserved.Error()) {
		t.Errorf("failed = %+v, want attempt 2 with ErrUnserved", d)
	}
}
