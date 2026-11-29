//go:build live

package integration_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/standards-lab/docinfer"
	"github.com/standards-lab/docproc/dispatch"
	"github.com/standards-lab/go-core/graph"

	"github.com/JaimeStill/capstone-bunrei/internal/app"
	"github.com/JaimeStill/capstone-bunrei/internal/config"
)

const liveProfile = "standard@v1"

func TestLive_StartingProfileEmbedsUnderTheKey(t *testing.T) {
	if os.Getenv("AI_GATEWAY_TOKEN") == "" {
		t.Skip("AI_GATEWAY_TOKEN is unset; mise run test:live grants it from fnox.toml")
	}
	t.Chdir("..")
	t.Setenv("BUNREI_ENV", "")
	t.Setenv("BUNREI_JOBS_WORK_DIR", t.TempDir())
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load the configuration: %v", err)
	}
	dims := 0
	for _, p := range cfg.Profiles {
		if p.VersionedName() == liveProfile {
			dims = *p.Decoded.Embeddings.Dimensions
		}
	}
	if dims == 0 {
		t.Fatalf("the base configuration names no profile %s", liveProfile)
	}

	a := app.New(cfg, io.Discard)
	n := a.Nodes()
	a.Graph().Replace(n.InferenceCache, func(*graph.Scope) (func(context.Context) (docinfer.Cache, error), error) {
		return func(context.Context) (docinfer.Cache, error) { return docinfer.NewMemoryCache(), nil }, nil
	})
	sys, err := a.Graph().Build(n.Pipelines)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	set := sys.Get(n.Pipelines)
	if err := set.Start(t.Context()); err != nil {
		t.Fatalf("start the pipelines against the gateway: %v", err)
	}
	pipeline, ok := set.Pipeline(liveProfile)
	if !ok {
		t.Fatalf("the started set holds no %s pipeline; it holds %v", liveProfile, set.Names())
	}

	text := "The cat sat on the warm windowsill all afternoon."
	sum := sha256.Sum256([]byte(text))
	sha := hex.EncodeToString(sum[:])
	content := dispatch.NewMemoryContent()
	if err := content.Put(t.Context(), sha, strings.NewReader(text)); err != nil {
		t.Fatal(err)
	}
	part := dispatch.Part{ID: "/", Name: "live.txt", Size: int64(len(text)), SHA256: sha}
	input := docinfer.Input{Event: dispatch.Event{
		Part:   part,
		Stage:  dispatch.Identity{Name: "text", Version: "1", Config: "live"},
		Output: &dispatch.Output{Kind: dispatch.TextOutput, Name: "text", MediaType: "text/plain", SHA256: sha},
	}}
	inputs := func(yield func(docinfer.Input, error) bool) { yield(input, nil) }

	var chunks []docinfer.Chunk
	for r, err := range pipeline.Run(t.Context(), content, inputs, docinfer.Options{}) {
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if r.Batch != nil {
			chunks = append(chunks, r.Batch.Chunks...)
		}
	}
	if len(chunks) == 0 {
		t.Fatal("Run embedded no chunk of the text")
	}
	for _, c := range chunks {
		if c.Error != "" {
			t.Fatalf("chunk %d failed: %s", c.Index, c.Error)
		}
		v, err := docinfer.DecodeVector(c.Vector)
		if err != nil {
			t.Fatalf("chunk %d: %v", c.Index, err)
		}
		if len(v) != dims {
			t.Errorf("chunk %d's vector has %d dimensions, want the profile's %d", c.Index, len(v), dims)
		}
	}
}
