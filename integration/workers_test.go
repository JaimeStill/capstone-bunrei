//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"uuid"

	"github.com/standards-lab/docinfer"
	"github.com/standards-lab/docinfer/job"
	"github.com/standards-lab/docproc/dispatch"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-core/event"
	"github.com/standards-lab/go-core/process/processtest"
	"github.com/standards-lab/go-web-sdk/webtest"

	"github.com/JaimeStill/capstone-bunrei/client"
	"github.com/JaimeStill/capstone-bunrei/integration"
)

const (
	dimensions     = 1024
	passage        = "passage: "
	recoveryMarker = "the paragraph the first instance never finishes"
)

type inference struct {
	*aitest.Endpoint
	hold func(text string) bool

	mu       sync.Mutex
	embedded []string
	held     chan struct{}
	once     sync.Once
}

func newInference(t *testing.T, hold func(text string) bool) *inference {
	t.Helper()
	g := &inference{hold: hold, held: make(chan struct{})}
	g.Endpoint = aitest.Serve(t, aitest.Routes{
		Models: func(context.Context, aitest.ModelsRequest) aitest.Reply {
			var r aitest.ModelsReply
			for _, e := range integration.Listing {
				r.Entries = append(r.Entries, jsontext.Value(e))
			}
			return r
		},
		Tokenize: func(_ context.Context, req aitest.TokenizeRequest) aitest.Reply {
			return aitest.TokenizeReply{Count: len(strings.Fields(req.Prompt))}
		},
		Embeddings: g.embed,
		ChatCompletions: func(ctx context.Context, req aitest.ChatRequest) aitest.Reply {
			if g.hold != nil && g.hold(req.Messages[len(req.Messages)-1].Text) {
				return g.park(ctx)
			}
			return aitest.ChatReply{Chunks: []string{`{}`}, PromptTokens: 4, CompletionTokens: 1}
		},
	})
	return g
}

func stalled(t *testing.T) *inference {
	return newInference(t, func(string) bool { return true })
}

func (g *inference) embed(ctx context.Context, req aitest.EmbeddingRequest) aitest.Reply {
	if g.hold != nil && slices.ContainsFunc(req.Input, g.hold) {
		return g.park(ctx)
	}
	vectors := make([][]float32, len(req.Input))
	for i := range vectors {
		vectors[i] = make([]float32, dimensions)
		vectors[i][0] = float32(i + 1)
	}
	g.mu.Lock()
	for _, text := range req.Input {
		g.embedded = append(g.embedded, strings.TrimPrefix(text, passage))
	}
	g.mu.Unlock()
	return aitest.EmbeddingsReply{Vectors: vectors, PromptTokens: len(req.Input)}
}

func (g *inference) park(ctx context.Context) aitest.Reply {
	g.once.Do(func() { close(g.held) })
	<-ctx.Done()
	return aitest.ErrorReply{Status: http.StatusServiceUnavailable, Message: "parked"}
}

func (g *inference) answered() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.embedded)
}

func gatewayOf(g *inference) integration.Options {
	return integration.Options{Gateway: g.Endpoint}
}

func pending(j client.Job) bool {
	return j.State == client.StateQueued || j.State == client.StateRunning
}

func sameJob(a, b client.Job) bool {
	return a.ID == b.ID && a.Profile == b.Profile && a.Name == b.Name && a.Size == b.Size && a.SHA256 == b.SHA256
}

func getJob(t *testing.T, c *webtest.Client, id string) client.Job {
	t.Helper()
	return webtest.Decode[client.Job](t, c.Get(t, "/api/jobs/"+id), http.StatusOK)
}

func awaitState(t *testing.T, c *webtest.Client, id string, state client.State) client.Job {
	t.Helper()
	var j client.Job
	processtest.WaitFor(t, fmt.Sprintf("job %s %s", id, state), func() bool {
		j = getJob(t, c, id)
		return j.State == state
	})
	return j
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

func textSubmit(content string) client.Submit {
	return client.Submit{
		ID:        "submit-" + uuid.NewV7().String(),
		Profile:   "standard@v1",
		Name:      "story.txt",
		MediaType: "text/plain",
		Content:   []byte(content),
	}
}

func kill(t *testing.T, s *integration.Service) {
	t.Helper()
	port := "BUNREI_SERVER_PORT=" + s.Addr()[strings.LastIndex(s.Addr(), ":")+1:]
	parent := strconv.Itoa(os.Getpid())
	stats, err := filepath.Glob("/proc/[0-9]*/stat")
	if err != nil {
		t.Fatalf("list processes: %v", err)
	}
	for _, stat := range stats {
		dir := filepath.Dir(stat)
		b, err := os.ReadFile(stat)
		if err != nil {
			continue
		}
		fields := strings.Fields(string(b[bytes.LastIndexByte(b, ')')+1:]))
		if len(fields) < 2 || fields[1] != parent {
			continue
		}
		env, err := os.ReadFile(filepath.Join(dir, "environ"))
		if err != nil || !slices.Contains(strings.Split(string(env), "\x00"), port) {
			continue
		}
		pid, err := strconv.Atoi(filepath.Base(dir))
		if err != nil {
			t.Fatalf("pid %s: %v", dir, err)
		}
		if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
			t.Fatalf("kill %d: %v", pid, err)
		}
		s.Wait(t)
		return
	}
	t.Fatalf("no child process serves %s", s.Addr())
}

func TestWorkers_ASubmittedTextDocumentReachesCompleted(t *testing.T) {
	g := newInference(t, nil)
	s := integration.Start(t, gatewayOf(g))
	c := s.Client()
	js := jetStream(t)

	j := webtest.Decode[client.Job](t, c.Post(t, "/api/jobs", textSubmit("The worker runs this short story to the end: "+uuid.NewV7().String())), http.StatusAccepted)
	got := awaitState(t, c, j.ID, client.StateCompleted)
	if got.Manifest == nil || len(got.Manifest.Attempts) != 1 || got.Manifest.Attempts[0].Done == nil {
		t.Fatalf("GetJob = %+v, want a manifest whose one attempt carries its Done", got)
	}
	if d := got.Manifest.Attempts[0].Done; d.Outputs == 0 || d.Counts.Embedded == 0 {
		t.Errorf("the attempt's Done = %+v, want the text's output embedded", d)
	}
	if len(g.answered()) == 0 {
		t.Error("the gateway embedded nothing, want the text's chunks")
	}

	events := jobEvents(t, js, j.ID)
	types := eventTypes(events)
	if len(types) < 3 || types[0] != client.TypeQueued || types[1] != client.TypeStarted || types[len(types)-1] != client.TypeCompleted ||
		len(ofType(events, client.TypeOutput)) == 0 || len(ofType(events, client.TypeBatch)) == 0 {
		t.Fatalf("BUNREI_JOBS holds %v for the job, want queued, started, its outputs and batches, and completed", types)
	}
	var started client.Started
	if err := json.Unmarshal(events[1].Data, &started); err != nil {
		t.Fatalf("started data: %v", err)
	}
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	if started.Attempt != 1 || started.Replica != host {
		t.Errorf("started = attempt %d, replica %q; want 1, the host name %q", started.Attempt, started.Replica, host)
	}
	processtest.WaitFor(t, "the job's work message acknowledged", func() bool {
		return len(workMessages(t, js, j.ID)) == 0
	})

	if code := s.Stop(t); code != 0 {
		t.Fatalf("exit = %d, want 0:\n%s", code, s.Output())
	}
}

func cached(t *testing.T, ctx context.Context, db *sql.DB, keys []string) bool {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM docinfer_cache WHERE key = ANY($1)", keys).Scan(&n); err != nil {
		t.Fatalf("count the cached embeddings: %v", err)
	}
	return n == len(keys)
}

func embeddingKeys(t *testing.T, started event.Event, texts []string) []string {
	t.Helper()
	var s client.Started
	if err := json.Unmarshal(started.Data, &s); err != nil {
		t.Fatalf("started data: %v", err)
	}
	keys := make([]string, len(texts))
	for i, text := range texts {
		sum := sha256.Sum256([]byte(text))
		keys[i] = docinfer.Key(s.Profile.Embeddings, hex.EncodeToString(sum[:]))
	}
	return keys
}

func story(id string, paragraphs, words int, last string) string {
	ps := make([]string, paragraphs)
	for i := range ps {
		ws := make([]string, words)
		for k := range ws {
			ws[k] = fmt.Sprintf("%s-p%dw%d", id, i, k)
		}
		ps[i] = strings.Join(ws, " ")
	}
	ps[len(ps)-1] = last
	return strings.Join(ps, "\n\n")
}

func TestWorkers_AKilledInstancesJobFinishesOnTheOther(t *testing.T) {
	id := strings.ReplaceAll(uuid.NewV7().String(), "-", "")
	env := []string{
		"BUNREI_NATS_QUEUE_STREAM=RECOVERY_" + strings.ToUpper(id),
		"BUNREI_NATS_QUEUE_SUBJECT=recovery." + id + ".work",
		"BUNREI_NATS_QUEUE_DEAD_LETTER=recovery." + id + ".work.dead",
		"BUNREI_JOBS_WORK_WORKER_ACK_WAIT=2s",
		"BUNREI_JOBS_WORK_WORKER_BACKOFF=100ms",
		"BUNREI_JOBS_INDEX_LEASE=2s",
	}
	var once sync.Once
	g := newInference(t, func(text string) bool {
		holds := false
		if strings.HasPrefix(text, passage) && strings.Contains(text, recoveryMarker) {
			once.Do(func() { holds = true })
		}
		return holds
	})
	opts := integration.Options{Gateway: g.Endpoint, Env: env}
	first := integration.Start(t, opts)
	js := jetStream(t)
	db := integration.Database(t)
	ctx := context.Background()

	submit := textSubmit(story(id, 24, 400, recoveryMarker+" "+id))
	submit.Extract = &docinfer.Extract{Name: "facts", Prompt: "The facts.", Schema: []byte(`{"type":"object"}`)}
	j := webtest.Decode[client.Job](t, first.Client().Post(t, "/api/jobs", submit), http.StatusAccepted)
	select {
	case <-g.held:
	case <-time.After(processtest.Failsafe):
		t.Fatalf("the first instance never asked for the held paragraph:\n%s", first.Output())
	}
	var startedFirst event.Event
	processtest.WaitFor(t, "the first attempt's started", func() bool {
		starts := ofType(jobEvents(t, js, j.ID), client.TypeStarted)
		if len(starts) > 0 {
			startedFirst = starts[0]
		}
		return len(starts) == 1
	})
	var finished []string
	processtest.WaitFor(t, "the first attempt's finished embeddings cached", func() bool {
		finished = g.answered()
		return len(finished) > 0 && cached(t, ctx, db, embeddingKeys(t, startedFirst, finished))
	})
	processtest.WaitFor(t, "the first attempt's part, output, and batch events", func() bool {
		es := jobEvents(t, js, j.ID)
		return len(ofType(es, client.TypePart)) > 0 && len(ofType(es, client.TypeOutput)) > 0 && len(ofType(es, client.TypeBatch)) > 0
	})

	second := integration.Start(t, opts)
	kill(t, first)
	got := awaitState(t, second.Client(), j.ID, client.StateCompleted)

	events := subjectEvents(t, j.ID)
	starts := ofType(events, client.TypeStarted)
	if len(starts) != 2 {
		t.Fatalf("BUNREI_JOBS holds %d started events, want the killed attempt's and the other instance's", len(starts))
	}
	var s client.Started
	if err := json.Unmarshal(starts[1].Data, &s); err != nil {
		t.Fatalf("started data: %v", err)
	}
	if s.Attempt != 2 {
		t.Errorf("the second started is attempt %d, want the redelivery's 2", s.Attempt)
	}
	if failed := ofType(events, client.TypeAttemptFailed); len(failed) != 0 {
		t.Errorf("BUNREI_JOBS holds %d attempt.failed events, want none from a killed attempt", len(failed))
	}
	if m := got.Manifest; m == nil || len(m.Attempts) != 2 || m.Attempts[0].Done != nil || m.Attempts[1].Done == nil {
		t.Fatalf("GetJob manifest = %+v, want two attempts, the second alone carrying a Done", got.Manifest)
	}

	reEmitted(t, events, starts, got)

	again := g.answered()[len(finished):]
	for _, text := range finished {
		if slices.Contains(again, text) {
			t.Errorf("the other instance embedded %.40q again; want it replayed from the cache", text)
		}
	}
	if !slices.ContainsFunc(again, func(text string) bool { return strings.Contains(text, recoveryMarker) }) {
		t.Error("the other instance never embedded the held paragraph; want the job finished past the first attempt's work")
	}

	if code := second.Stop(t); code != 0 {
		t.Fatalf("exit = %d, want 0:\n%s", code, second.Output())
	}
}

func reEmitted(t *testing.T, es []event.Event, starts []event.Event, got client.Job) {
	t.Helper()
	cut := slices.IndexFunc(es, func(e event.Event) bool { return e.ID == starts[1].ID })
	first, second := es[:cut], es[cut+1:]
	ids := map[string]bool{}
	for _, e := range first {
		ids[e.ID] = true
	}

	parts := map[string]string{}
	for _, e := range ofType(second, client.TypePart) {
		parts[decodeEvent[dispatch.Event](t, e).Part.ID] = e.ID
	}
	for _, e := range ofType(second, client.TypePart) {
		p := decodeEvent[dispatch.Event](t, e).Part
		if p.Parent == "" {
			causedBy(t, e, starts[1].ID)
		} else {
			causedBy(t, e, parts[p.Parent])
		}
	}
	for _, e := range ofType(second, client.TypeOutput) {
		causedBy(t, e, parts[decodeEvent[dispatch.Event](t, e).Part.ID])
	}
	inferences := ofType(second, client.TypeInference)
	if len(inferences) == 0 {
		t.Errorf("the second attempt appended %v, want its extraction's inference", eventTypes(second))
	}
	for _, e := range inferences {
		causedBy(t, e, parts[decodeEvent[docinfer.Inference](t, e).Part])
	}
	for _, e := range ofType(second, client.TypeBatch) {
		causedBy(t, e, starts[1].ID)
	}
	for _, typ := range []string{client.TypePart, client.TypeOutput, client.TypeInference, client.TypeBatch} {
		for _, e := range ofType(second, typ) {
			if ids[e.ID] {
				t.Errorf("the second attempt's %s carries %s, the first attempt's ID", typ, e.ID)
			}
		}
	}

	content := func(es []event.Event) (map[string]bool, map[string]bool) {
		found, outs := map[string]bool{}, map[string]bool{}
		for _, e := range ofType(es, client.TypePart) {
			found[decodeEvent[dispatch.Event](t, e).Part.ID] = true
		}
		for _, e := range ofType(es, client.TypeOutput) {
			d := decodeEvent[dispatch.Event](t, e)
			outs[d.Part.ID+" "+d.Output.SHA256] = true
		}
		return found, outs
	}
	firstParts, firstOutputs := content(first)
	secondParts, secondOutputs := content(second)
	if len(firstParts) == 0 || len(firstOutputs) == 0 {
		t.Fatalf("the first attempt appended %v, want a part's content before the kill", eventTypes(first))
	}
	for id := range firstParts {
		if !secondParts[id] {
			t.Errorf("the second attempt never re-emitted part %q", id)
		}
	}
	for key := range firstOutputs {
		if !secondOutputs[key] {
			t.Errorf("the second attempt never re-emitted output %q", key)
		}
	}

	var tally client.Tally
	batches := ofType(es, client.TypeBatch)
	for _, e := range batches {
		tally.Add(e.Extensions[client.ExtBatchDigest], len(decodeEvent[docinfer.Batch](t, e).Chunks))
	}
	if len(ofType(first, client.TypeBatch)) == 0 || len(ofType(second, client.TypeBatch)) == 0 {
		t.Errorf("the subject's batches are %d of the first attempt's and %d of the second's, want both attempts'", len(ofType(first, client.TypeBatch)), len(ofType(second, client.TypeBatch)))
	}
	want, m := tally.Manifest(), decodeEvent[client.Manifest](t, es[len(es)-1])
	if es[len(es)-1].Type != client.TypeCompleted || m.Batches != len(batches) || m.Batches != want.Batches || m.Chunks != want.Chunks || m.Digest != want.Digest {
		t.Errorf("completed's manifest = %d batches, %d chunks, digest %s; want the tally over both attempts' %d batches, %+v", m.Batches, m.Chunks, m.Digest, len(batches), want)
	}
	if got.Manifest == nil || got.Manifest.Digest != want.Digest {
		t.Errorf("GetJob manifest = %+v, want completed's", got.Manifest)
	}
}

func mbox(id string, messages, words int) []byte {
	var b strings.Builder
	for i := 1; i <= messages; i++ {
		ws := make([]string, words)
		for k := range ws {
			ws[k] = fmt.Sprintf("%sm%dw%d", id, i, k)
		}
		fmt.Fprintf(&b, "From sender@example.com Mon Jan  1 00:%02d:00 2024\n", i)
		fmt.Fprintf(&b, "From: Sender <sender@example.com>\nTo: Reader <reader@example.com>\n")
		fmt.Fprintf(&b, "Subject: Message %d\nDate: Mon, 1 Jan 2024 00:%02d:00 +0000\n", i, i)
		fmt.Fprintf(&b, "Message-ID: <%s.%d@example.com>\nContent-Type: text/plain; charset=utf-8\n\n", id, i)
		fmt.Fprintf(&b, "%s\n\n", strings.Join(ws, " "))
	}
	return []byte(b.String())
}

func messagesIn(id, text string) []int {
	var found []int
	for _, m := range regexp.MustCompile(regexp.QuoteMeta(id)+`m(\d+)w`).FindAllStringSubmatch(text, -1) {
		n, _ := strconv.Atoi(m[1])
		if !slices.Contains(found, n) {
			found = append(found, n)
		}
	}
	return found
}

func cursors(t *testing.T, es []event.Event) []uint64 {
	t.Helper()
	var afters []uint64
	for _, e := range ofType(es, client.TypeOutput) {
		if after := decodeEvent[dispatch.Event](t, e).After; after != 0 {
			afters = append(afters, after)
		}
	}
	return afters
}

func lastCheckpoint(t *testing.T, es []event.Event) uint64 {
	t.Helper()
	var after uint64
	for _, e := range ofType(es, client.TypeCheckpoint) {
		after = decodeEvent[job.Checkpoint](t, e).After
	}
	return after
}

func TestWorkers_AKilledInstancesMailStoreJobResumesFromItsCheckpoint(t *testing.T) {
	const messages, heldMessage = 12, 8
	id := strings.ReplaceAll(uuid.NewV7().String(), "-", "")
	env := []string{
		"BUNREI_NATS_QUEUE_STREAM=RESUME_" + strings.ToUpper(id),
		"BUNREI_NATS_QUEUE_SUBJECT=resume." + id + ".work",
		"BUNREI_NATS_QUEUE_DEAD_LETTER=resume." + id + ".work.dead",
		"BUNREI_JOBS_CHECKPOINT_EVERY=1",
		"BUNREI_JOBS_WORK_WORKER_ACK_WAIT=2s",
		"BUNREI_JOBS_WORK_WORKER_BACKOFF=100ms",
		"BUNREI_JOBS_INDEX_LEASE=2s",
	}
	var once sync.Once
	g := newInference(t, func(text string) bool {
		holds := false
		if strings.HasPrefix(text, passage) && slices.Contains(messagesIn(id, text), heldMessage) {
			once.Do(func() { holds = true })
		}
		return holds
	})
	opts := integration.Options{Gateway: g.Endpoint, Env: env}
	first := integration.Start(t, opts)
	js := jetStream(t)
	db := integration.Database(t)
	ctx := context.Background()

	submit := client.Submit{
		ID:        "submit-" + uuid.NewV7().String(),
		Profile:   "standard@v1",
		Name:      "store.mbox",
		MediaType: "application/mbox",
		Content:   mbox(id, messages, 40),
	}
	j := webtest.Decode[client.Job](t, first.Client().Post(t, "/api/jobs", submit), http.StatusAccepted)
	select {
	case <-g.held:
	case <-time.After(processtest.Failsafe):
		t.Fatalf("the first instance never asked for message %d's embedding:\n%s", heldMessage, first.Output())
	}
	var startedFirst event.Event
	var checkpoint uint64
	processtest.WaitFor(t, "the first attempt's checkpoint", func() bool {
		es := jobEvents(t, js, j.ID)
		if starts := ofType(es, client.TypeStarted); len(starts) == 1 {
			startedFirst = starts[0]
		}
		checkpoint = lastCheckpoint(t, es)
		return startedFirst.ID != "" && checkpoint >= 2
	})
	kill(t, first)
	checkpoint = lastCheckpoint(t, jobEvents(t, js, j.ID))
	if checkpoint >= heldMessage {
		t.Fatalf("the first attempt's checkpoint is after message %d, want one before the held message %d", checkpoint, heldMessage)
	}

	finished := g.answered()
	keys := embeddingKeys(t, startedFirst, finished)
	if _, err := db.ExecContext(ctx, "DELETE FROM docinfer_cache WHERE key = ANY($1)", keys); err != nil {
		t.Fatalf("drop the first attempt's cached embeddings: %v", err)
	}

	second := integration.Start(t, opts)
	got := awaitState(t, second.Client(), j.ID, client.StateCompleted)

	events := subjectEvents(t, j.ID)
	starts := ofType(events, client.TypeStarted)
	if len(starts) != 2 {
		t.Fatalf("BUNREI_JOBS holds %d started events, want the killed attempt's and the other instance's", len(starts))
	}
	cut := slices.IndexFunc(events, func(e event.Event) bool { return e.ID == starts[1].ID })
	before, after := events[:cut], events[cut+1:]
	if c := lastCheckpoint(t, before); c != checkpoint {
		t.Fatalf("the first attempt's last checkpoint = %d, want the %d read before the kill", c, checkpoint)
	}

	resumed := cursors(t, after)
	if len(resumed) == 0 || resumed[0] != checkpoint+1 {
		t.Errorf("the second attempt's message cursors = %v, want them to start at message %d, after the checkpoint", resumed, checkpoint+1)
	}
	for _, c := range resumed {
		if c <= checkpoint {
			t.Errorf("the second attempt dispatched message %d again, at or before the checkpoint %d", c, checkpoint)
		}
	}
	all := slices.Concat(cursors(t, before), resumed)
	for m := uint64(1); m <= messages; m++ {
		if !slices.Contains(all, m) {
			t.Errorf("no attempt dispatched message %d; cursors %v", m, all)
		}
	}

	again := g.answered()[len(finished):]
	var embedded []int
	for _, text := range again {
		embedded = append(embedded, messagesIn(id, text)...)
	}
	for _, m := range embedded {
		if uint64(m) <= checkpoint {
			t.Errorf("the other instance embedded message %d, at or before the checkpoint %d, with its cache dropped; want it never dispatched again", m, checkpoint)
		}
	}
	if !slices.Contains(embedded, heldMessage) {
		t.Errorf("the other instance embedded messages %v, want the held message %d among them", embedded, heldMessage)
	}

	if m := got.Manifest; m == nil || len(m.Attempts) != 2 || m.Attempts[1].Done == nil {
		t.Fatalf("GetJob manifest = %+v, want two attempts, the second carrying a Done", got.Manifest)
	}
	if code := second.Stop(t); code != 0 {
		t.Fatalf("exit = %d, want 0:\n%s", code, second.Output())
	}
}
