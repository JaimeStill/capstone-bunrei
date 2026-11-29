//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/standards-lab/docinfer"
	"github.com/standards-lab/go-core/process/processtest"

	"github.com/JaimeStill/capstone-bunrei/client"
	"github.com/JaimeStill/capstone-bunrei/domain/jobs"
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

func TestClient_PromptOverridesCreateRenameMoveActivateDelete(t *testing.T) {
	full, silent := uniqueProfile("client"), uniqueProfile("mute")
	s := integration.Start(t, integration.Options{Env: []string{
		servedProfiles(t, configtest.Profile(full, 1), withoutStage(t, configtest.Profile(silent, 1), "transcription")),
	}})
	c := protocol(t, s, http.DefaultTransport)
	ctx := context.Background()
	profile := full + "@v1"

	created, err := c.CreatePromptOverride(ctx, client.CreatePromptOverride{
		Profile: profile, Stage: client.StageVision, Name: "terse", Instructions: "Describe the image tersely.",
	})
	if err != nil {
		t.Fatalf("CreatePromptOverride: %v", err)
	}
	if created.Profile != profile || created.Stage != client.StageVision || created.Name != "terse" || created.Active || created.Used != nil {
		t.Errorf("CreatePromptOverride = %+v, want terse, inactive and unused", created)
	}
	if got, err := c.GetPromptOverride(ctx, created.ID); err != nil || got.ID != created.ID || got.Instructions != created.Instructions {
		t.Errorf("GetPromptOverride = %+v, %v; want %+v", got, err, created)
	}

	renamed, err := c.UpdatePromptOverride(ctx, client.UpdatePromptOverride{
		ID: created.ID, Profile: profile, Stage: client.StageVision, Name: "brief", Instructions: "Describe the image briefly.",
	})
	if err != nil || renamed.Name != "brief" || renamed.Instructions != "Describe the image briefly." {
		t.Fatalf("rename = %+v, %v; want brief", renamed, err)
	}
	active, err := c.ActivatePromptOverride(ctx, created.ID)
	if err != nil || !active.Active {
		t.Fatalf("ActivatePromptOverride = %+v, %v; want it active", active, err)
	}
	moved, err := c.UpdatePromptOverride(ctx, client.UpdatePromptOverride{
		ID: created.ID, Profile: profile, Stage: client.StageTranscription, Name: "brief", Instructions: "Transcribe briefly.",
	})
	if err != nil || moved.Stage != client.StageTranscription || moved.Active {
		t.Fatalf("move = %+v, %v; want it in transcription, inactive", moved, err)
	}
	if active, err = c.ActivatePromptOverride(ctx, created.ID); err != nil || !active.Active {
		t.Fatalf("ActivatePromptOverride of the moved override = %+v, %v; want it active", active, err)
	}
	if again, err := c.ActivatePromptOverride(ctx, created.ID); err != nil || !again.Updated.Equal(active.Updated) {
		t.Errorf("ActivatePromptOverride of the active override = %+v, %v; want it unchanged", again, err)
	}
	inactive, err := c.DeactivatePromptOverride(ctx, created.ID)
	if err != nil || inactive.Active {
		t.Fatalf("DeactivatePromptOverride = %+v, %v; want it inactive", inactive, err)
	}

	other, err := c.CreatePromptOverride(ctx, client.CreatePromptOverride{
		Profile: profile, Stage: client.StageTranscription, Name: "verbose", Instructions: "Transcribe everything.",
	})
	if err != nil {
		t.Fatalf("CreatePromptOverride verbose: %v", err)
	}
	page, err := c.ListPromptOverrides(ctx, client.ListPromptOverrides{Profile: profile, Size: 1})
	if err != nil {
		t.Fatalf("ListPromptOverrides: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != other.ID || !page.More || page.Next == "" || page.Total == nil || *page.Total != 2 {
		t.Errorf("the first page = %+v, want verbose, newest, with more, a cursor, and a total of 2", page)
	}
	next, err := c.ListPromptOverrides(ctx, client.ListPromptOverrides{Profile: profile, Size: 1, Cursor: page.Next})
	if err != nil || len(next.Items) != 1 || next.Items[0].ID != created.ID || next.More {
		t.Errorf("the page after the cursor = %+v, %v; want brief alone", next, err)
	}
	inactiveOnly := false
	if got, err := c.ListPromptOverrides(ctx, client.ListPromptOverrides{Profile: profile, Stage: client.StageVision, Active: &inactiveOnly}); err != nil || len(got.Items) != 0 {
		t.Errorf("the inactive vision overrides = %+v, %v; want none", got, err)
	}

	unknown := uuid.NewV7().String()
	refusals := []struct {
		name     string
		call     func() error
		sentinel *client.Problem
	}{
		{"a taken name", func() error {
			_, err := c.CreatePromptOverride(ctx, client.CreatePromptOverride{Profile: profile, Stage: client.StageTranscription, Name: "verbose", Instructions: "x"})
			return err
		}, client.ErrPromptOverrideNameTaken},
		{"a profile not served", func() error {
			_, err := c.CreatePromptOverride(ctx, client.CreatePromptOverride{Profile: "standard@v9", Stage: client.StageVision, Name: "x", Instructions: "x"})
			return err
		}, client.ErrUnknownProfile},
		{"a stage the profile doesn't run", func() error {
			_, err := c.UpdatePromptOverride(ctx, client.UpdatePromptOverride{ID: other.ID, Profile: silent + "@v1", Stage: client.StageTranscription, Name: "x", Instructions: "x"})
			return err
		}, client.ErrUnknownProfile},
		{"a stage that is neither", func() error {
			_, err := c.CreatePromptOverride(ctx, client.CreatePromptOverride{Profile: profile, Stage: "audio", Name: "x", Instructions: "x"})
			return err
		}, client.ErrInvalidRequest},
		{"an ID that is not a UUID", func() error {
			_, err := c.GetPromptOverride(ctx, "override-1")
			return err
		}, client.ErrInvalidRequest},
		{"a list by a stage that is neither", func() error {
			_, err := c.ListPromptOverrides(ctx, client.ListPromptOverrides{Stage: "audio"})
			return err
		}, client.ErrInvalidRequest},
		{"an unknown override's Get", func() error {
			_, err := c.GetPromptOverride(ctx, unknown)
			return err
		}, client.ErrPromptOverrideNotFound},
		{"an unknown override's Activate", func() error {
			_, err := c.ActivatePromptOverride(ctx, unknown)
			return err
		}, client.ErrPromptOverrideNotFound},
		{"an unknown override's Delete", func() error { return c.DeletePromptOverride(ctx, unknown) }, client.ErrPromptOverrideNotFound},
	}
	for _, tc := range refusals {
		wantProblem(t, tc.name, tc.call(), tc.sentinel)
	}

	if err := c.DeletePromptOverride(ctx, created.ID); err != nil {
		t.Fatalf("DeletePromptOverride: %v", err)
	}
	_, err = c.GetPromptOverride(ctx, created.ID)
	wantProblem(t, "GetPromptOverride after the delete", err, client.ErrPromptOverrideNotFound)

	if code := s.Stop(t); code != 0 {
		t.Fatalf("exit = %d, want 0:\n%s", code, s.Output())
	}
}

func TestClient_GetCurrentPromptFollowsActivation(t *testing.T) {
	full, silent := uniqueProfile("current"), uniqueProfile("quiet")
	specified := configtest.Profile(full, 1)
	specified.Specification.Vision = visionSpecification
	s := integration.Start(t, integration.Options{Env: []string{
		servedProfiles(t, specified, withoutStage(t, configtest.Profile(silent, 1), "transcription")),
	}})
	c := protocol(t, s, http.DefaultTransport)
	ctx := context.Background()
	profile := full + "@v1"

	byDefault := client.CurrentPrompt{Profile: profile, Stage: client.StageVision, Instructions: "Describe the image.", Specification: visionSpecification}
	if got, err := c.GetCurrentPrompt(ctx, profile, client.StageVision); err != nil || !reflect.DeepEqual(got, byDefault) {
		t.Errorf("GetCurrentPrompt before activation = %+v, %v; want the default %+v", got, err, byDefault)
	}
	o, err := c.CreatePromptOverride(ctx, client.CreatePromptOverride{
		Profile: profile, Stage: client.StageVision, Name: "terse", Instructions: "Describe the image tersely.",
	})
	if err != nil {
		t.Fatalf("CreatePromptOverride: %v", err)
	}
	active, err := c.ActivatePromptOverride(ctx, o.ID)
	if err != nil {
		t.Fatalf("ActivatePromptOverride: %v", err)
	}
	got, err := c.GetCurrentPrompt(ctx, profile, client.StageVision)
	if err != nil || got.Override == nil || got.Override.ID != active.ID || !got.Override.Active || !got.Override.Updated.Equal(active.Updated) ||
		got.Instructions != active.Instructions || got.Specification != visionSpecification {
		t.Errorf("GetCurrentPrompt after activation = %+v, %v; want the active override %+v, its instructions, and the specification", got, err, active)
	}
	if got, err := c.GetCurrentPrompt(ctx, profile, client.StageTranscription); err != nil || got.Override != nil || got.Instructions != "" {
		t.Errorf("GetCurrentPrompt of transcription = %+v, %v; want its empty default", got, err)
	}
	if _, err := c.DeactivatePromptOverride(ctx, o.ID); err != nil {
		t.Fatalf("DeactivatePromptOverride: %v", err)
	}
	if got, err := c.GetCurrentPrompt(ctx, profile, client.StageVision); err != nil || !reflect.DeepEqual(got, byDefault) {
		t.Errorf("GetCurrentPrompt after Deactivate = %+v, %v; want the default %+v", got, err, byDefault)
	}
	if got, err := c.GetPromptOverride(ctx, o.ID); err != nil || got.Used != nil {
		t.Errorf("GetPromptOverride after the reads = %+v, %v; want it unused", got, err)
	}

	_, err = c.GetCurrentPrompt(ctx, "standard@v9", client.StageVision)
	wantProblem(t, "a profile not served", err, client.ErrUnknownProfile)
	_, err = c.GetCurrentPrompt(ctx, silent+"@v1", client.StageTranscription)
	wantProblem(t, "a stage the profile doesn't run", err, client.ErrUnknownProfile)
	_, err = c.GetCurrentPrompt(ctx, profile, "audio")
	wantProblem(t, "a stage that is neither", err, client.ErrInvalidRequest)

	if code := s.Stop(t); code != 0 {
		t.Fatalf("exit = %d, want 0:\n%s", code, s.Output())
	}
}

func TestClient_AUsedPromptOverrideIsRefused(t *testing.T) {
	full := uniqueProfile("used")
	s := integration.Start(t, integration.Options{Env: []string{servedProfiles(t, configtest.Profile(full, 1))}})
	c := protocol(t, s, http.DefaultTransport)
	ctx := context.Background()
	o, err := c.CreatePromptOverride(ctx, client.CreatePromptOverride{Profile: full + "@v1", Stage: client.StageVision, Name: "used", Instructions: "x"})
	if err != nil {
		t.Fatalf("CreatePromptOverride: %v", err)
	}
	if _, err := integration.Database(t).ExecContext(ctx, "UPDATE prompt_override SET used_at = CURRENT_TIMESTAMP WHERE id = $1", o.ID); err != nil {
		t.Fatalf("mark the override used: %v", err)
	}

	_, err = c.UpdatePromptOverride(ctx, client.UpdatePromptOverride{ID: o.ID, Profile: o.Profile, Stage: o.Stage, Name: "renamed", Instructions: "x"})
	wantProblem(t, "UpdatePromptOverride of a used override", err, client.ErrPromptOverrideUsed)
	wantProblem(t, "DeletePromptOverride of a used override", c.DeletePromptOverride(ctx, o.ID), client.ErrPromptOverrideUsed)
	if got, err := c.GetPromptOverride(ctx, o.ID); err != nil || got.Used == nil || got.Name != "used" {
		t.Errorf("GetPromptOverride = %+v, %v; want it unchanged, with its used time", got, err)
	}

	if code := s.Stop(t); code != 0 {
		t.Fatalf("exit = %d, want 0:\n%s", code, s.Output())
	}
}

func visionPrompt(t *testing.T, p client.Profile) string {
	t.Helper()
	if p.Resolved.Vision == nil {
		t.Fatalf("%s has no vision identity", p.Name)
	}
	var settings struct {
		Prompt string `json:"prompt"`
	}
	if err := json.Unmarshal([]byte(p.Resolved.Vision.Settings), &settings); err != nil {
		t.Fatalf("%s vision settings %q: %v", p.Name, p.Resolved.Vision.Settings, err)
	}
	return settings.Prompt
}

func listed(t *testing.T, c *client.Client, name string) client.Profile {
	t.Helper()
	list, err := c.ListProfiles(context.Background())
	if err != nil {
		t.Fatalf("ListProfiles: %v", err)
	}
	for _, p := range list {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("ListProfiles = %+v, want %s among them", list, name)
	return client.Profile{}
}

func TestClient_AnAttemptStartResolvesTheActiveOverrideAndFreezesIt(t *testing.T) {
	full := uniqueProfile("resolved")
	specified := configtest.Profile(full, 1)
	specified.Specification.Vision = visionSpecification
	s := integration.Start(t, integration.Options{Gateway: newInference(t, nil).Endpoint, Env: []string{servedProfiles(t, specified)}})
	c := protocol(t, s, http.DefaultTransport)
	js := jetStream(t)
	ctx := context.Background()
	profile := full + "@v1"

	byDefault := listed(t, c, profile)
	if got, want := visionPrompt(t, byDefault), "Describe the image.\n\n"+visionSpecification; got != want {
		t.Fatalf("ListProfiles vision prompt before activation = %q, want the default %q", got, want)
	}
	o, err := c.CreatePromptOverride(ctx, client.CreatePromptOverride{
		Profile: profile, Stage: client.StageVision, Name: "terse", Instructions: "Describe the image tersely.",
	})
	if err != nil {
		t.Fatalf("CreatePromptOverride: %v", err)
	}
	if _, err := c.ActivatePromptOverride(ctx, o.ID); err != nil {
		t.Fatalf("ActivatePromptOverride: %v", err)
	}
	composed := "Describe the image tersely.\n\n" + visionSpecification

	active := listed(t, c, profile)
	if got := visionPrompt(t, active); got != composed {
		t.Errorf("ListProfiles vision prompt after activation = %q, want the override's %q", got, composed)
	}
	if got, err := c.GetPromptOverride(ctx, o.ID); err != nil || got.Used != nil {
		t.Errorf("GetPromptOverride after ListProfiles = %+v, %v; want it unused", got, err)
	}

	req := textSubmit("The attempt resolves its prompts at its start: " + uuid.NewV7().String())
	req.Profile = profile
	j, err := c.Submit(ctx, req)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	var started client.Started
	processtest.WaitFor(t, "the job's started", func() bool {
		starts := ofType(jobEvents(t, js, j.ID), jobs.TypeStarted)
		if len(starts) == 0 {
			return false
		}
		if err := json.Unmarshal(starts[0].Data, &started); err != nil {
			t.Fatalf("started data: %v", err)
		}
		return true
	})
	if got := visionPrompt(t, client.Profile{Name: "started", Resolved: started.Profile}); got != composed {
		t.Errorf("started vision prompt = %q, want the override's %q", got, composed)
	}
	if !reflect.DeepEqual(started.Profile, active.Resolved) {
		t.Errorf("started profile = %+v, want the one ListProfiles showed for the override, %+v", started.Profile, active.Resolved)
	}
	sum := hex.EncodeToString(sha256.New().Sum(nil))
	if docinfer.Key(*started.Profile.Vision, sum) == docinfer.Key(*byDefault.Resolved.Vision, sum) {
		t.Error("the started vision's cache key is the default's, want it to differ with the prompt")
	}
	if !reflect.DeepEqual(started.Profile.Embeddings, byDefault.Resolved.Embeddings) {
		t.Errorf("started embeddings = %+v, want the default's %+v", started.Profile.Embeddings, byDefault.Resolved.Embeddings)
	}

	used, err := c.GetPromptOverride(ctx, o.ID)
	if err != nil || used.Used == nil {
		t.Fatalf("GetPromptOverride after the attempt start = %+v, %v; want its used time", used, err)
	}
	_, err = c.UpdatePromptOverride(ctx, client.UpdatePromptOverride{ID: o.ID, Profile: o.Profile, Stage: o.Stage, Name: "renamed", Instructions: "x"})
	wantProblem(t, "UpdatePromptOverride of a resolved override", err, client.ErrPromptOverrideUsed)
	wantProblem(t, "DeletePromptOverride of a resolved override", c.DeletePromptOverride(ctx, o.ID), client.ErrPromptOverrideUsed)

	awaitState(t, s.Client(), j.ID, client.StateCompleted)
	if again, err := c.GetPromptOverride(ctx, o.ID); err != nil || again.Used == nil || !again.Used.Equal(*used.Used) || again.Name != "terse" {
		t.Errorf("GetPromptOverride after the job = %+v, %v; want it unchanged, its first used time kept", again, err)
	}

	if code := s.Stop(t); code != 0 {
		t.Fatalf("exit = %d, want 0:\n%s", code, s.Output())
	}
}
