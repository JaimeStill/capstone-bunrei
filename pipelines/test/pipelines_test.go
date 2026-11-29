package pipelines_test

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"net/http"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/standards-lab/docinfer"
	"github.com/standards-lab/docinfer/profile"
	"github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/format/completions"

	"github.com/JaimeStill/capstone-bunrei/internal/config"
	"github.com/JaimeStill/capstone-bunrei/pipelines"
)

const settingsJSON = `{
	"vision": {
		"endpoint": "vision", "model": "vision", "prompt": "Describe the image.", "max_tokens": 2048,
		"native": {"temperature": 1.0, "top_p": 0.95, "top_k": 64}, "max_pixels": 2580480, "layer_words": 100
	},
	"transcription": {"endpoint": "audio", "model": "audio", "max_tokens": 512, "native": {"temperature": 0}},
	"extraction": {"endpoint": "agent", "model": "agent", "max_tokens": 4096, "window_runes": 100000},
	"embeddings": {
		"endpoint": "embedding", "model": "embedding", "dimensions": 1024, "tokenizer": "embedding",
		"batch": 16, "chunk_size": 480, "chunk_runes": 8192
	},
	"pending": 16, "batch_bytes": 524288, "words_per_second": 8
}`

var everyAlias = []string{
	`{"id":"vision","root":"nvidia/Gemma-4-26B-A4B-NVFP4"}`,
	`{"id":"audio","root":"google/gemma-4-E4B-it"}`,
	`{"id":"agent","root":"openai/gpt-oss-120b"}`,
	`{"id":"embedding","root":"intfloat/multilingual-e5-large"}`,
}

func torii(t *testing.T, models func(context.Context, aitest.ModelsRequest) aitest.Reply) *aitest.Endpoint {
	t.Helper()
	return aitest.Serve(t, aitest.Routes{Models: models})
}

func listing(entries ...string) func(context.Context, aitest.ModelsRequest) aitest.Reply {
	return func(context.Context, aitest.ModelsRequest) aitest.Reply {
		var r aitest.ModelsReply
		for _, e := range entries {
			r.Entries = append(r.Entries, jsontext.Value(e))
		}
		return r
	}
}

func newProfile(t *testing.T, name string, e *aitest.Endpoint) pipelines.Profile {
	t.Helper()
	s, err := profile.Decode([]byte(settingsJSON))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	return pipelines.Profile{Name: name, Settings: s, Clients: clients(t, e)}
}

func clients(t *testing.T, e *aitest.Endpoint) profile.Clients {
	t.Helper()
	client := func(opts ai.Options) *ai.Client {
		c, err := ai.New(e.URL(), http.DefaultClient, completions.New(completions.Options{}), opts)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	e5 := ai.Options{Embedding: ai.EmbeddingProfile{InputTypes: map[ai.InputType]ai.InputConvention{
		ai.InputDocument: {Prefix: "passage: "},
		ai.InputQuery:    {Prefix: "query: "},
	}}}
	return profile.Clients{
		Vision:        client(ai.Options{}),
		Transcription: client(ai.Options{TranscriptionMode: ai.TranscribeChat}),
		Extraction:    client(ai.Options{}),
		Embeddings:    client(e5),
		Tokenizer:     client(e5),
	}
}

func newSet(t *testing.T, profiles ...pipelines.Profile) *pipelines.Set {
	t.Helper()
	bounds, err := docinfer.NewBounds(4, 32, 4, 4)
	if err != nil {
		t.Fatal(err)
	}
	return pipelines.New(pipelines.Config{
		Profiles: profiles,
		Bounds:   bounds,
		OpenCache: func(context.Context) (docinfer.Cache, error) {
			return docinfer.NewMemoryCache(), nil
		},
	})
}

func TestStart_BuildsEachProfilesPipeline(t *testing.T) {
	e := torii(t, listing(everyAlias...))
	set := newSet(t, newProfile(t, "standard@v1", e), newProfile(t, "standard@v2", e))
	if got := set.Names(); len(got) != 0 {
		t.Errorf("Names before Start = %v, want none", got)
	}

	if err := set.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if got := set.Names(); len(got) != 2 || got[0] != "standard@v1" || got[1] != "standard@v2" {
		t.Errorf("Names = %v, want [standard@v1 standard@v2], in configuration order", got)
	}
	p, ok := set.Pipeline("standard@v1")
	if !ok {
		t.Fatal("Pipeline(standard@v1) holds none")
	}
	pr := p.Profile()
	if pr.Vision == nil || pr.Vision.Model != "nvidia/Gemma-4-26B-A4B-NVFP4" {
		t.Errorf("vision %+v, want the listing's root", pr.Vision)
	}
	if pr.Extraction == nil || pr.Extraction.Model != "openai/gpt-oss-120b" {
		t.Errorf("extraction %+v, want the listing's root", pr.Extraction)
	}
	if pr.Embeddings.Model != "intfloat/multilingual-e5-large" || pr.Dimensions != 1024 {
		t.Errorf("embeddings %+v, dimensions %d, want the listing's root and 1024", pr.Embeddings, pr.Dimensions)
	}
	if got, ok := set.Profile("standard@v1"); !ok || !reflect.DeepEqual(got, pr) {
		t.Errorf("Profile(standard@v1) = %+v, %t; want the pipeline's Profile %+v", got, ok, pr)
	}
	if _, ok := set.Pipeline("standard@v3"); ok {
		t.Error("Pipeline(standard@v3) holds one, want none for a profile not configured")
	}
	if _, ok := set.Profile("standard@v3"); ok {
		t.Error("Profile(standard@v3) holds one, want none for a profile not configured")
	}
}

func TestStart_FailsNamingTheProfileAndCapability(t *testing.T) {
	e := torii(t, listing(everyAlias[0], everyAlias[1], everyAlias[3]))
	set := newSet(t, newProfile(t, "standard@v1", e))

	err := set.Start(t.Context())
	if !errors.Is(err, docinfer.ErrRequest) {
		t.Fatalf("Start = %v, want an error matching docinfer.ErrRequest", err)
	}
	for _, want := range []string{`profile "standard@v1"`, `extraction: endpoint`, `"agent"`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Start = %v, want it to name %s", err, want)
		}
	}
	if names := set.Names(); len(names) != 0 {
		t.Errorf("Names after a failed Start = %v, want none", names)
	}
	if _, ok := set.Pipeline("standard@v1"); ok {
		t.Error("Pipeline(standard@v1) holds one after a failed Start")
	}
}

func TestStart_NamesTheListingAnEndpointRefused(t *testing.T) {
	e := torii(t, func(context.Context, aitest.ModelsRequest) aitest.Reply {
		return aitest.ErrorReply{Status: http.StatusUnauthorized, Message: "no key"}
	})
	set := newSet(t, newProfile(t, "standard@v1", e))

	err := set.Start(t.Context())
	if err == nil {
		t.Fatal("Start succeeded over endpoints that refuse their listings")
	}
	for _, want := range []string{`profile "standard@v1": vision: endpoint "vision"'s model listing`, "401", "no key"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Start = %v, want it to name %s", err, want)
		}
	}
}

func TestStart_FailsOnTheCache(t *testing.T) {
	e := torii(t, listing(everyAlias...))
	bounds, err := docinfer.NewBounds(1, 1, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	set := pipelines.New(pipelines.Config{
		Profiles: []pipelines.Profile{newProfile(t, "standard@v1", e)},
		Bounds:   bounds,
		OpenCache: func(context.Context) (docinfer.Cache, error) {
			return nil, errors.New("unreachable")
		},
	})
	if err := set.Start(t.Context()); err == nil || !strings.Contains(err.Error(), "cache: unreachable") {
		t.Errorf("Start = %v, want the cache's error", err)
	}
	if got := len(e.Requests()); got != 0 {
		t.Errorf("the endpoint got %d requests, want none once the cache failed", got)
	}
}

func TestNew_PanicsOnAWiringDefect(t *testing.T) {
	bounds, err := docinfer.NewBounds(1, 1, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	open := func(context.Context) (docinfer.Cache, error) { return docinfer.NewMemoryCache(), nil }
	for _, tc := range []struct {
		name string
		cfg  pipelines.Config
		want string
	}{
		{"nil bounds", pipelines.Config{OpenCache: open}, "nil Bounds"},
		{"nil cache", pipelines.Config{Bounds: bounds}, "nil OpenCache"},
		{"a name twice", pipelines.Config{Bounds: bounds, OpenCache: open,
			Profiles: []pipelines.Profile{{Name: "standard@v1"}, {Name: "standard@v1"}}}, `"standard@v1" twice`},
		{"a vision specification without vision", pipelines.Config{Bounds: bounds, OpenCache: open,
			Profiles: []pipelines.Profile{{Name: "standard@v1", Specification: pipelines.Specification{Vision: "Use Markdown."}}}},
			`"standard@v1": a vision specification without vision`},
		{"a transcription specification without transcription", pipelines.Config{Bounds: bounds, OpenCache: open,
			Profiles: []pipelines.Profile{{Name: "standard@v1", Specification: pipelines.Specification{Transcription: "Spell names."}}}},
			`"standard@v1": a transcription specification without transcription`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r == nil || !strings.Contains(r.(string), tc.want) {
					t.Errorf("New panicked with %v, want %s", r, tc.want)
				}
			}()
			pipelines.New(tc.cfg)
		})
	}
}

func TestPrompt_Compose(t *testing.T) {
	for _, tc := range []struct {
		name   string
		prompt pipelines.Prompt
		want   string
	}{
		{"both parts", pipelines.Prompt{Instructions: "Transcribe.", Specification: "Use Markdown."}, "Transcribe.\n\nUse Markdown."},
		{"instructions alone", pipelines.Prompt{Instructions: "Transcribe."}, "Transcribe."},
		{"specification alone", pipelines.Prompt{Specification: "Use Markdown."}, "Use Markdown."},
		{"neither", pipelines.Prompt{}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.prompt.Compose(); got != tc.want {
				t.Errorf("Compose = %q, want %q", got, tc.want)
			}
		})
	}
}

func prompts(t *testing.T, pr docinfer.Profile) (vision, transcription string) {
	t.Helper()
	var v, tr struct {
		Prompt string `json:"prompt"`
	}
	if err := json.Unmarshal([]byte(pr.Vision.Settings), &v); err != nil {
		t.Fatalf("vision settings %q: %v", pr.Vision.Settings, err)
	}
	if err := json.Unmarshal([]byte(pr.Transcription.Settings), &tr); err != nil {
		t.Fatalf("transcription settings %q: %v", pr.Transcription.Settings, err)
	}
	return v.Prompt, tr.Prompt
}

func TestStart_HandsDocinferTheComposedPrompts(t *testing.T) {
	e := torii(t, listing(everyAlias...))
	p := newProfile(t, "standard@v1", e)
	p.Specification = pipelines.Specification{Vision: "Use Markdown.", Transcription: "Spell names as written."}
	set := newSet(t, p)

	if err := set.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	pr, _ := set.Profile("standard@v1")
	vision, transcription := prompts(t, pr)
	if vision != "Describe the image.\n\nUse Markdown." {
		t.Errorf("vision prompt = %q, want the instructions, a blank line, and the specification", vision)
	}
	if transcription != "Spell names as written." {
		t.Errorf("transcription prompt = %q, want the specification alone under no instructions", transcription)
	}

	defaults, ok := set.Prompts("standard@v1")
	if !ok || defaults.Vision == nil || defaults.Transcription == nil {
		t.Fatalf("Prompts(standard@v1) = %+v, %t; want both stages", defaults, ok)
	}
	if *defaults.Vision != (pipelines.Prompt{Instructions: "Describe the image.", Specification: "Use Markdown."}) {
		t.Errorf("Prompts vision = %+v, want the settings' prompt and the specification", *defaults.Vision)
	}
	if *defaults.Transcription != (pipelines.Prompt{Specification: "Spell names as written."}) {
		t.Errorf("Prompts transcription = %+v, want no instructions and the specification", *defaults.Transcription)
	}
	if p.Settings.Vision.Prompt != "Describe the image." {
		t.Errorf("the configured settings' vision prompt = %q, want it left as configured", p.Settings.Vision.Prompt)
	}
	if _, ok := set.Prompts("standard@v3"); ok {
		t.Error("Prompts(standard@v3) holds some, want none for a profile not configured")
	}
}

func TestPrompts_NilForAStageTheProfileDoesntRun(t *testing.T) {
	e := torii(t, listing(everyAlias...))
	p := newProfile(t, "standard@v1", e)
	p.Settings.Transcription = nil
	set := newSet(t, p)

	defaults, ok := set.Prompts("standard@v1")
	if !ok || defaults.Vision == nil || defaults.Transcription != nil {
		t.Errorf("Prompts(standard@v1) = %+v, %t; want vision's alone", defaults, ok)
	}
}

func TestStart_SendsTheBaseFilesPromptsUnchanged(t *testing.T) {
	data, err := os.ReadFile("../../config.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Profiles config.ProfilesConfig `json:"profiles"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if err := file.Profiles.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	e := torii(t, listing(everyAlias...))
	var profiles []pipelines.Profile
	for _, p := range file.Profiles {
		profiles = append(profiles, pipelines.Profile{
			Name:          p.VersionedName(),
			Settings:      p.Decoded,
			Specification: pipelines.Specification(p.Specification),
			Clients:       clients(t, e),
		})
	}
	set := newSet(t, profiles...)

	if err := set.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	pr, ok := set.Profile("standard@v1")
	if !ok {
		t.Fatal("Profile(standard@v1) holds none")
	}
	vision, transcription := prompts(t, pr)
	if want := "Transcribe the text in this picture. If it has no text, describe it in one sentence."; vision != want {
		t.Errorf("vision prompt = %q, want today's %q byte for byte", vision, want)
	}
	if transcription != "" {
		t.Errorf("transcription prompt = %q, want none", transcription)
	}
}

func TestBuild_TheDefaultPromptsBuildTheStartupProfileListingNothing(t *testing.T) {
	var listings atomic.Int64
	e := torii(t, func(ctx context.Context, req aitest.ModelsRequest) aitest.Reply {
		listings.Add(1)
		return listing(everyAlias...)(ctx, req)
	})
	p := newProfile(t, "standard@v1", e)
	p.Specification = pipelines.Specification{Vision: "Use Markdown."}
	set := newSet(t, p)
	if err := set.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	listed := listings.Load()
	startup, _ := set.Pipeline("standard@v1")

	defaults, _ := set.Prompts("standard@v1")
	built, err := set.Build("standard@v1", defaults)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if built == startup {
		t.Error("Build returned the startup pipeline, want a new one")
	}
	if !reflect.DeepEqual(built.Profile(), startup.Profile()) {
		t.Errorf("Build's Profile = %+v, want the startup pipeline's %+v", built.Profile(), startup.Profile())
	}
	if got := listings.Load(); got != listed {
		t.Errorf("the endpoint listed its models %d times more on Build, want none", got-listed)
	}
}

func TestBuild_OtherInstructionsChangeTheStagesIdentityAlone(t *testing.T) {
	e := torii(t, listing(everyAlias...))
	p := newProfile(t, "standard@v1", e)
	p.Specification = pipelines.Specification{Vision: "Use Markdown."}
	set := newSet(t, p)
	if err := set.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	startup, _ := set.Profile("standard@v1")

	others, _ := set.Prompts("standard@v1")
	others.Vision.Instructions = "Describe the image tersely."
	built, err := set.Build("standard@v1", others)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	got := built.Profile()
	vision, _ := prompts(t, got)
	if vision != "Describe the image tersely.\n\nUse Markdown." {
		t.Errorf("vision prompt = %q, want the given instructions, a blank line, and the specification", vision)
	}
	if reflect.DeepEqual(got.Vision, startup.Vision) {
		t.Error("vision's identity is the startup pipeline's, want it to differ with its prompt")
	}
	if !reflect.DeepEqual(got.Transcription, startup.Transcription) || !reflect.DeepEqual(got.Embeddings, startup.Embeddings) ||
		!reflect.DeepEqual(got.Extraction, startup.Extraction) {
		t.Errorf("Build's Profile = %+v, want every identity but vision's the startup pipeline's %+v", got, startup)
	}
	if still, _ := set.Profile("standard@v1"); !reflect.DeepEqual(still, startup) {
		t.Error("the Set's pipeline changed after Build, want it the startup one")
	}
}

func TestBuild_Refuses(t *testing.T) {
	e := torii(t, listing(everyAlias...))
	set := newSet(t, newProfile(t, "standard@v1", e))
	defaults, _ := set.Prompts("standard@v1")
	if _, err := set.Build("standard@v1", defaults); err == nil {
		t.Error("Build before Start = nil, want a refusal")
	}
	if err := set.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if _, err := set.Build("standard@v9", defaults); err == nil || !strings.Contains(err.Error(), "standard@v9") {
		t.Errorf("Build of a profile not configured = %v, want a refusal naming it", err)
	}
	if _, err := set.Build("standard@v1", pipelines.Prompts{Vision: defaults.Vision}); err == nil {
		t.Error("Build leaving out a stage the profile runs = nil, want a refusal")
	}
}
