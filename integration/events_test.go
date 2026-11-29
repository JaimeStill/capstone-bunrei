//go:build integration

package integration_test

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"unicode/utf16"
	"uuid"

	"github.com/standards-lab/docinfer"
	"github.com/standards-lab/docproc/dispatch"
	"github.com/standards-lab/go-core/event"
	"github.com/standards-lab/go-core/process/processtest"

	"github.com/JaimeStill/capstone-bunrei/client"
	"github.com/JaimeStill/capstone-bunrei/integration"
)

func subjectEvents(t *testing.T, job string) []event.Event {
	t.Helper()
	a := integration.Compose(t)
	n := a.Nodes()
	sys, err := a.Graph().Build(n.JobJournal)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	journal := sys.Get(n.JobJournal)
	start(t, "job journal", journal)
	var es []event.Event
	for entry, err := range journal.Read(context.Background(), sys.Get(n.Config).NATS.Prefix+"."+job, 0) {
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		es = append(es, entry.Event)
	}
	return es
}

func utf16le(text string, lone bool) []byte {
	b := []byte{0xff, 0xfe}
	for _, u := range utf16.Encode([]rune(text)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	if lone {
		b = binary.LittleEndian.AppendUint16(b, 0xd800)
	}
	return b
}

func decodeEvent[T any](t *testing.T, e event.Event) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(e.Data, &v); err != nil {
		t.Fatalf("%s %s data: %v", e.Type, e.ID, err)
	}
	return v
}

func causedBy(t *testing.T, e event.Event, want string) {
	t.Helper()
	if got := e.Extensions[client.ExtCausation]; got != want {
		t.Errorf("%s %s: causationid %q, want %q", e.Type, e.ID, got, want)
	}
}

func TestEvents_EveryContentUpdateIsOnTheJobsSubjectCausedByItsPart(t *testing.T) {
	s := integration.Start(t, gatewayOf(newInference(t, nil)))
	c := protocol(t, s, http.DefaultTransport)
	ctx := context.Background()

	j, err := c.Submit(ctx, client.Submit{
		ID:        "submit-" + uuid.NewV7().String(),
		Profile:   "standard@v1",
		Name:      "legacy.txt",
		MediaType: "text/plain",
		Content:   utf16le("Notes kept in UTF-16, one unit of them undecodable, which the text stage warns of: "+uuid.NewV7().String(), true),
		Extract:   &docinfer.Extract{Name: "facts", Prompt: "The facts.", Schema: []byte(`{"type":"object"}`)},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	var got client.Job
	processtest.WaitFor(t, fmt.Sprintf("job %s completed", j.ID), func() bool {
		if got, err = c.GetJob(ctx, j.ID); err != nil {
			t.Fatalf("GetJob: %v", err)
		}
		return got.State == client.StateCompleted
	})

	es := subjectEvents(t, j.ID)
	starts, completed := ofType(es, client.TypeStarted), es[len(es)-1]
	if len(starts) != 1 || completed.Type != client.TypeCompleted {
		t.Fatalf("the job's subject holds %v, want one attempt, completed last", eventTypes(es))
	}
	for _, typ := range []string{client.TypePart, client.TypeOutput, client.TypeWarning, client.TypeInference, client.TypeBatch} {
		if len(ofType(es, typ)) == 0 {
			t.Errorf("the job's subject holds %v, want a %s", eventTypes(es), typ)
		}
	}

	parts := map[string]string{}
	for _, e := range ofType(es, client.TypePart) {
		parts[decodeEvent[dispatch.Event](t, e).Part.ID] = e.ID
	}
	if len(parts) != 1 || ofType(es, client.TypePart)[0].Extensions[client.ExtCausation] != starts[0].ID {
		t.Errorf("part events name %v, want the input alone, caused by started", parts)
	}
	for _, typ := range []string{client.TypeOutput, client.TypeWarning} {
		for _, e := range ofType(es, typ) {
			causedBy(t, e, parts[decodeEvent[dispatch.Event](t, e).Part.ID])
		}
	}
	for _, e := range ofType(es, client.TypeInference) {
		causedBy(t, e, parts[decodeEvent[docinfer.Inference](t, e).Part])
	}

	var tally client.Tally
	for _, e := range ofType(es, client.TypeBatch) {
		causedBy(t, e, starts[0].ID)
		b := decodeEvent[docinfer.Batch](t, e)
		if e.Extensions[client.ExtBatchDigest] != b.Digest() || e.Extensions[client.ExtBatchChunks] != strconv.Itoa(len(b.Chunks)) {
			t.Errorf("batch %s: batchdigest %q, batchchunks %q; want %q, %d", e.ID, e.Extensions[client.ExtBatchDigest], e.Extensions[client.ExtBatchChunks], b.Digest(), len(b.Chunks))
		}
		tally.Add(e.Extensions[client.ExtBatchDigest], len(b.Chunks))
	}
	want, m := tally.Manifest(), decodeEvent[client.Manifest](t, completed)
	if m.Batches != want.Batches || m.Chunks != want.Chunks || m.Digest != want.Digest {
		t.Errorf("completed's manifest = %d batches, %d chunks, digest %s; want the tally over the subject's batches, %+v", m.Batches, m.Chunks, m.Digest, want)
	}
	if got.Manifest == nil || got.Manifest.Digest != want.Digest {
		t.Errorf("GetJob manifest = %+v, want completed's", got.Manifest)
	}

	if code := s.Stop(t); code != 0 {
		t.Fatalf("exit = %d, want 0:\n%s", code, s.Output())
	}
}

func eventTypes(es []event.Event) []string {
	ts := make([]string, len(es))
	for i, e := range es {
		ts[i] = e.Type
	}
	return ts
}
