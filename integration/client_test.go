//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/standards-lab/docinfer"
	"github.com/standards-lab/go-core/process/processtest"

	"github.com/JaimeStill/capstone-bunrei/client"
	"github.com/JaimeStill/capstone-bunrei/integration"
	"github.com/JaimeStill/capstone-bunrei/internal/config/configtest"
)

func protocol(t *testing.T, s *integration.Service, transport http.RoundTripper) *client.Client {
	t.Helper()
	c, err := client.New(s.URL()+"/api", &http.Client{Transport: transport})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

func wantProblem(t *testing.T, what string, err error, sentinel *client.Problem) {
	t.Helper()
	p, ok := errors.AsType[*client.Problem](err)
	if !ok || !errors.Is(err, sentinel) || p.Status != sentinel.Status {
		t.Errorf("%s = %v, want the %d problem %s", what, err, sentinel.Status, sentinel.Type)
	}
}

func TestClient_SubmitGetJobAndCancelJob(t *testing.T) {
	s := integration.Start(t, gatewayOf(stalled(t)))
	c := protocol(t, s, http.DefaultTransport)
	ctx := context.Background()
	req := submitRequest()

	j, err := c.Submit(ctx, req)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	raw := sha256.Sum256(req.Content)
	if j.State != client.StateQueued || j.SHA256 != hex.EncodeToString(raw[:]) || j.Size != int64(len(req.Content)) || j.Name != req.Name {
		t.Errorf("Submit = %+v, want the job queued over the request's content", j)
	}
	if again, err := c.Submit(ctx, req); err != nil || !sameJob(again, j) || !pending(again) {
		t.Errorf("the identical retry = %+v, %v; want the first job %+v, queued or running", again, err, j)
	}
	if got, err := c.GetJob(ctx, j.ID); err != nil || !sameJob(got, j) || !pending(got) {
		t.Errorf("GetJob = %+v, %v; want %+v, queued or running", got, err, j)
	}

	conflict := req
	conflict.Name = "renamed.json"
	_, err = c.Submit(ctx, conflict)
	wantProblem(t, "a retry with another name", err, client.ErrSubmitConflict)

	big := submitRequest()
	big.Content = make([]byte, 4<<20+1)
	_, err = c.Submit(ctx, big)
	wantProblem(t, "a document past the limit", err, client.ErrContentTooLarge)

	extracting := submitRequest()
	extracting.Document = &docinfer.Extract{Name: "all", Prompt: strings.Repeat("p", 300<<10), Schema: []byte(`{"type":"object"}`)}
	_, err = c.Submit(ctx, extracting)
	wantProblem(t, "extracts past 256 KiB", err, client.ErrExtractionTooLarge)

	missing := submitRequest()
	missing.ID = ""
	_, err = c.Submit(ctx, missing)
	wantProblem(t, "a Submit without its ID", err, client.ErrInvalidRequest)

	unprofiled := submitRequest()
	unprofiled.Profile = ""
	_, err = c.Submit(ctx, unprofiled)
	wantProblem(t, "a Submit without its profile", err, client.ErrInvalidRequest)

	_, err = c.GetJob(ctx, uuid.NewV7().String())
	wantProblem(t, "GetJob of an unknown job", err, client.ErrJobNotFound)
	_, err = c.GetJob(ctx, "not-a-uuid")
	wantProblem(t, "GetJob of a malformed ID", err, client.ErrInvalidRequest)

	if err := c.CancelJob(ctx, j.ID); err != nil {
		t.Fatalf("CancelJob: %v", err)
	}
	processtest.WaitFor(t, "the job cancelled", func() bool {
		got, err := c.GetJob(ctx, j.ID)
		return err == nil && got.State == client.StateCancelled
	})
	wantProblem(t, "a second CancelJob", c.CancelJob(ctx, j.ID), client.ErrJobEnded)

	if code := s.Stop(t); code != 0 {
		t.Fatalf("exit = %d, want 0:\n%s", code, s.Output())
	}
}

func TestClient_GetOutputStreamsStoredContent(t *testing.T) {
	s := integration.Start(t, integration.Options{})
	c := protocol(t, s, http.DefaultTransport)

	a := integration.Compose(t)
	n := a.Nodes()
	sys, err := a.Graph().Build(n.Content)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	ctx := context.Background()
	start(t, "storage", sys.Get(n.Storage))

	body := "an output the client reads back, put at " + time.Now().Format(time.RFC3339Nano)
	raw := sha256.Sum256([]byte(body))
	sum := hex.EncodeToString(raw[:])

	_, err = c.GetOutput(ctx, sum)
	wantProblem(t, "GetOutput of an absent output", err, client.ErrOutputNotFound)

	if err := sys.Get(n.Content).Put(ctx, sum, strings.NewReader(body)); err != nil {
		t.Fatalf("Put: %v", err)
	}
	out, err := c.GetOutput(ctx, sum)
	if err != nil {
		t.Fatalf("GetOutput: %v", err)
	}
	got, err := io.ReadAll(out)
	_ = out.Close()
	if err != nil || string(got) != body {
		t.Errorf("GetOutput streamed %q, %v; want %q", got, err, body)
	}

	if code := s.Stop(t); code != 0 {
		t.Fatalf("exit = %d, want 0:\n%s", code, s.Output())
	}
}

func TestClient_UploadResumedThenCompleteUpload(t *testing.T) {
	s := integration.Start(t, integration.Options{Gateway: stalled(t).Endpoint, Env: []string{
		servedProfiles(t, configtest.Profile("standard", 1), configtest.Profile("standard", 2)),
	}})
	ctx := context.Background()

	const chunk = 16 << 10
	file := bytes.Repeat([]byte("a scanned page the client uploads. "), 3000)
	cut := &cutOff{base: http.DefaultTransport, at: 3}
	c := protocol(t, s, cut)

	id, err := c.Upload(ctx, "scan.pdf", "application/pdf", bytes.NewReader(file), client.UploadOptions{Attempts: 2, ChunkSize: chunk})
	if err != nil {
		t.Fatalf("Upload with its third append cut off: %v", err)
	}
	chunks := (len(file) + chunk - 1) / chunk
	if got := int(cut.patches.Load()); got != chunks+1 {
		t.Errorf("Upload sent %d appends, want the %d chunks and the cut-off one resent", got, chunks)
	}

	req := client.CompleteUpload{
		Upload:  id,
		Profile: "standard@v1",
		Extract: &docinfer.Extract{Name: "invoice", Prompt: "The total.", Schema: []byte(`{"type":"object"}`)},
	}
	j, err := c.CompleteUpload(ctx, req)
	if err != nil {
		t.Fatalf("CompleteUpload: %v", err)
	}
	raw := sha256.Sum256(file)
	if j.State != client.StateQueued || j.SHA256 != hex.EncodeToString(raw[:]) || j.Size != int64(len(file)) || j.Name != "scan.pdf" {
		t.Errorf("CompleteUpload = %+v, want the job queued over the uploaded file", j)
	}
	if again, err := c.CompleteUpload(ctx, req); err != nil || !sameJob(again, j) || !pending(again) {
		t.Errorf("the repeat = %+v, %v; want the first job %+v, queued or running", again, err, j)
	}
	if got, err := c.GetJob(ctx, j.ID); err != nil || !sameJob(got, j) || !pending(got) {
		t.Errorf("GetJob = %+v, %v; want %+v, queued or running", got, err, j)
	}

	unprofiled := req
	unprofiled.Profile = ""
	_, err = c.CompleteUpload(ctx, unprofiled)
	wantProblem(t, "a CompleteUpload without its profile", err, client.ErrInvalidRequest)

	extracting := req
	prompt := strings.Repeat("p", 90<<10)
	extracting.Extract = &docinfer.Extract{Name: "invoice", Prompt: prompt, Schema: []byte(`{"type":"object"}`)}
	extracting.Document = &docinfer.Extract{Name: "all", Prompt: prompt, Schema: []byte(`{"type":"object"}`)}
	extracting.Timeline = &docinfer.Extract{Name: "scenes", Prompt: prompt, Schema: []byte(`{"type":"object"}`)}
	_, err = c.CompleteUpload(ctx, extracting)
	wantProblem(t, "a CompleteUpload whose three extracts pass 256 KiB together", err, client.ErrExtractionTooLarge)

	req.Profile = "standard@v2"
	_, err = c.CompleteUpload(ctx, req)
	wantProblem(t, "a repeat with another profile", err, client.ErrSubmitConflict)
	req.Upload = uuid.NewV4().String()
	_, err = c.CompleteUpload(ctx, req)
	wantProblem(t, "CompleteUpload of an unknown upload", err, client.ErrUploadNotFound)

	if code := s.Stop(t); code != 0 {
		t.Fatalf("exit = %d, want 0:\n%s", code, s.Output())
	}
}

func TestClient_ConcurrentSubmitsOfOneIDYieldOneJob(t *testing.T) {
	s := integration.Start(t, gatewayOf(stalled(t)))
	c := protocol(t, s, http.DefaultTransport)
	ctx := context.Background()
	req := submitRequest()

	const n = 8
	var wg sync.WaitGroup
	results := make([]client.Job, n)
	errs := make([]error, n)
	for i := range n {
		wg.Go(func() { results[i], errs[i] = c.Submit(ctx, req) })
	}
	wg.Wait()

	ids := map[string]bool{}
	for i := range n {
		if errs[i] != nil || !pending(results[i]) {
			t.Errorf("Submit %d = %+v, %v; want the job queued or running", i, results[i], errs[i])
		}
		ids[results[i].ID] = true
	}
	if len(ids) != 1 {
		t.Fatalf("the Submits returned jobs %v, want one", ids)
	}
	if got, err := c.GetJob(ctx, results[0].ID); err != nil || !sameJob(got, results[0]) || !pending(got) {
		t.Errorf("GetJob = %+v, %v; want %+v, queued or running", got, err, results[0])
	}

	if code := s.Stop(t); code != 0 {
		t.Fatalf("exit = %d, want 0:\n%s", code, s.Output())
	}
}

func TestClient_ListProfilesInConfigurationOrder(t *testing.T) {
	s := integration.Start(t, integration.Options{Env: []string{
		servedProfiles(t, configtest.Profile("standard", 2), withoutExtraction(t, configtest.Profile("plain", 1)), configtest.Profile("standard", 1)),
	}})
	c := protocol(t, s, http.DefaultTransport)

	got, err := c.ListProfiles(context.Background())
	if err != nil {
		t.Fatalf("ListProfiles: %v", err)
	}
	var names []string
	for _, p := range got {
		names = append(names, p.Name)
	}
	if want := []string{"standard@v2", "plain@v1", "standard@v1"}; !slices.Equal(names, want) {
		t.Fatalf("ListProfiles names = %v, want %v, in configuration order", names, want)
	}
	for _, p := range got {
		r := p.Resolved
		if r.Vision == nil || r.Vision.Model != "nvidia/Gemma-4-26B-A4B-NVFP4" {
			t.Errorf("%s vision = %+v, want the listing's served model", p.Name, r.Vision)
		}
		if r.Transcription == nil || r.Transcription.Model != "google/gemma-4-E4B-it" {
			t.Errorf("%s transcription = %+v, want the listing's served model", p.Name, r.Transcription)
		}
		if r.Embeddings.Model != "intfloat/multilingual-e5-large" || r.Dimensions != 1024 {
			t.Errorf("%s embeddings = %+v at %d dimensions, want the listing's served model at 1024", p.Name, r.Embeddings, r.Dimensions)
		}
		switch {
		case p.Name == "plain@v1" && r.Extraction != nil:
			t.Errorf("plain@v1 extraction = %+v, want none", r.Extraction)
		case p.Name != "plain@v1" && (r.Extraction == nil || r.Extraction.Model != "openai/gpt-oss-120b"):
			t.Errorf("%s extraction = %+v, want the listing's served model", p.Name, r.Extraction)
		}
	}

	if code := s.Stop(t); code != 0 {
		t.Fatalf("exit = %d, want 0:\n%s", code, s.Output())
	}
}

func TestClient_AProfileBunreiDoesNotServeQueuesNothing(t *testing.T) {
	objects := composedStorage(t)
	s := integration.Start(t, integration.Options{Env: []string{
		servedProfiles(t, configtest.Profile("standard", 1), withoutExtraction(t, configtest.Profile("plain", 1))),
	}})
	db := integration.Database(t)
	js := jetStream(t)
	c := protocol(t, s, http.DefaultTransport)
	ctx := context.Background()
	journal, work := lastSequence(t, js, "BUNREI_JOBS"), lastSequence(t, js, "BUNREI_WORK")

	refusals := []struct {
		name    string
		profile string
	}{
		{"a profile not served", "standard@v9"},
		{"an extract of a profile without extraction", "plain@v1"},
	}
	for _, tc := range refusals {
		req := submitRequest()
		req.Profile = tc.profile
		req.Content = []byte("a document " + req.ID)
		_, err := c.Submit(ctx, req)
		wantProblem(t, "Submit of "+tc.name, err, client.ErrUnknownProfile)
		if got := uploadRows(t, db, "submission", "id", req.ID); got != 0 {
			t.Errorf("Submit of %s left %d submission records, want none", tc.name, got)
		}
		raw := sha256.Sum256(req.Content)
		sum := hex.EncodeToString(raw[:])
		if _, err := objects.Stat(ctx, "input/"+sum[:2]+"/"+sum); err == nil {
			t.Errorf("Submit of %s staged its input, want nothing staged", tc.name)
		}
	}

	file := []byte("an uploaded document " + uuid.NewV7().String())
	id, err := c.Upload(ctx, "scan.pdf", "application/pdf", bytes.NewReader(file), client.UploadOptions{})
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	for _, tc := range refusals {
		req := client.CompleteUpload{
			Upload:  id,
			Profile: tc.profile,
			Extract: &docinfer.Extract{Name: "invoice", Prompt: "The total.", Schema: []byte(`{"type":"object"}`)},
		}
		_, err := c.CompleteUpload(ctx, req)
		wantProblem(t, "CompleteUpload of "+tc.name, err, client.ErrUnknownProfile)
	}
	var assigned int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM completed_upload WHERE id = $1 AND job_id IS NOT NULL", id).Scan(&assigned); err != nil {
		t.Fatalf("count the upload's assigned jobs: %v", err)
	}
	if assigned != 0 {
		t.Errorf("the refused CompleteUploads assigned the upload a job, want none")
	}
	if got := lastSequence(t, js, "BUNREI_JOBS"); got != journal {
		t.Errorf("BUNREI_JOBS last sequence = %d after the refusals, want %d: no queued event", got, journal)
	}
	if got := lastSequence(t, js, "BUNREI_WORK"); got != work {
		t.Errorf("BUNREI_WORK last sequence = %d after the refusals, want %d: no work enqueued", got, work)
	}

	j, err := c.CompleteUpload(ctx, client.CompleteUpload{Upload: id, Profile: "plain@v1"})
	if err != nil || j.State != client.StateQueued || j.Profile != "plain@v1" {
		t.Errorf("CompleteUpload on plain@v1 without extracts = %+v, %v; want the job queued", j, err)
	}

	if code := s.Stop(t); code != 0 {
		t.Fatalf("exit = %d, want 0:\n%s", code, s.Output())
	}
}
