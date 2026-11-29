//go:build integration || image

package integration_test

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-core/event"

	"github.com/JaimeStill/capstone-bunrei/client"
	"github.com/JaimeStill/capstone-bunrei/integration"
)

const (
	dimensions = 1024
	passage    = "passage: "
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

func jetStream(t *testing.T) jetstream.JetStream {
	t.Helper()
	nc, err := natsgo.Connect(integration.NATSURL())
	if err != nil {
		t.Fatalf("connect to NATS: %v", err)
	}
	t.Cleanup(nc.Close)
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatalf("JetStream: %v", err)
	}
	return js
}

func jobEvents(t *testing.T, js jetstream.JetStream, job string) []event.Event {
	t.Helper()
	ctx := context.Background()
	stream, err := js.Stream(ctx, "BUNREI_JOBS")
	if err != nil {
		t.Fatalf("stream BUNREI_JOBS: %v", err)
	}
	subject := "bunrei.job." + job
	info, err := stream.Info(ctx, jetstream.WithSubjectFilter(subject))
	if err != nil {
		t.Fatalf("stream info: %v", err)
	}
	var events []event.Event
	for seq := info.State.FirstSeq; seq <= info.State.LastSeq; seq++ {
		msg, err := stream.GetMsg(ctx, seq)
		if errors.Is(err, jetstream.ErrMsgNotFound) {
			continue
		}
		if err != nil {
			t.Fatalf("message %d: %v", seq, err)
		}
		if msg.Subject != subject {
			continue
		}
		e, err := event.Decode(event.Header(msg.Header), msg.Data)
		if err != nil {
			t.Fatalf("decode message %d: %v", seq, err)
		}
		events = append(events, e)
	}
	return events
}

func eventTypes(es []event.Event) []string {
	ts := make([]string, len(es))
	for i, e := range es {
		ts[i] = e.Type
	}
	return ts
}

func decodeEvent[T any](t *testing.T, e event.Event) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(e.Data, &v); err != nil {
		t.Fatalf("%s %s data: %v", e.Type, e.ID, err)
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

func pending(j client.Job) bool {
	return j.State == client.StateQueued || j.State == client.StateRunning
}
