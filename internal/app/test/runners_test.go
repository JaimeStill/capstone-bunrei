package app_test

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/standards-lab/docinfer"
	"github.com/standards-lab/docproc/dispatch"
	"github.com/standards-lab/docproc/route"
	"github.com/standards-lab/docproc/stages"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-core/graph"

	"github.com/JaimeStill/capstone-bunrei/internal/app"
	"github.com/JaimeStill/capstone-bunrei/internal/app/apptest"
	"github.com/JaimeStill/capstone-bunrei/internal/config"
	"github.com/JaimeStill/capstone-bunrei/internal/config/configtest"
	"github.com/JaimeStill/capstone-bunrei/runners"
)

func TestRun_RefusesAMissingWorkDir(t *testing.T) {
	cfg := configtest.Config(t)
	cfg.Jobs.WorkDir = filepath.Join(t.TempDir(), "absent")
	var stderr syncBuffer
	a := app.New(cfg, io.Discard)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if code := a.Run(ctx, &stderr); code != 1 {
		t.Errorf("Run = %d, want 1", code)
	}
	got := stderr.String()
	for _, want := range []string{"service failed: ", "runners", "work_dir", cfg.Jobs.WorkDir, "doesn't exist"} {
		if !strings.Contains(got, want) {
			t.Errorf("stderr = %q, want it to name %s", got, want)
		}
	}
}

func TestGraph_RunnersAboveThePipelines(t *testing.T) {
	a := app.New(configtest.Config(t), io.Discard)
	sys := apptest.BuildAsRun(t, a)
	n := a.Nodes()

	for _, r := range []graph.Ref{n.SQL, n.Content, n.Pipelines, n.Runners} {
		if !sys.Has(r) {
			t.Fatalf("%s is not in the System\nlayers:\n%s", r.Name(), sys)
		}
	}
	for _, lower := range []graph.Ref{n.SQL, n.Pipelines} {
		if l, u := sys.LayerOf(lower), sys.LayerOf(n.Runners); l >= u {
			t.Errorf("%s in layer %d, %s in layer %d; want %s below", lower.Name(), l, n.Runners.Name(), u, lower.Name())
		}
	}
	if names := sys.Get(n.Runners).Names(); len(names) != 0 {
		t.Errorf("Names before the start = %v, want none: the runners are built at Start", names)
	}
	if t.Failed() {
		t.Logf("layers:\n%s", sys)
	}
}

type closingIndex struct{ *dispatch.MemoryIndex }

func (closingIndex) Close() error { return nil }

func gatewayListing(t *testing.T) string {
	t.Helper()
	e := aitest.Serve(t, aitest.Routes{Models: func(context.Context, aitest.ModelsRequest) aitest.Reply {
		var r aitest.ModelsReply
		for _, entry := range []string{
			`{"id":"vision","root":"nvidia/Gemma-4-26B-A4B-NVFP4"}`,
			`{"id":"audio","root":"google/gemma-4-E4B-it"}`,
			`{"id":"agent","root":"openai/gpt-oss-120b"}`,
			`{"id":"embedding","root":"intfloat/multilingual-e5-large"}`,
		} {
			r.Entries = append(r.Entries, jsontext.Value(entry))
		}
		return r
	}})
	return e.URL()
}

func TestRunners_StartComposesTheJobsConfiguration(t *testing.T) {
	cfg := configtest.Minimal()
	cfg.Storage.Endpoint = fmt.Sprintf("http://127.0.0.1:%d", configtest.ClosedPort(t))
	cfg.Storage.Account = "admin"
	cfg.Storage.Key = "secret"
	cfg.Gateway.Aliases = configtest.Aliases(gatewayListing(t))
	cfg.Profiles = config.ProfilesConfig{configtest.Profile("standard", 1), configtest.Profile("standard", 2)}
	cfg.Jobs.WorkDir = t.TempDir()
	cfg.Jobs.Exclude = []string{"video", "audio"}
	if err := cfg.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	leftover := filepath.Join(cfg.Jobs.WorkDir, "leftover")
	if err := os.WriteFile(leftover, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	a := app.New(cfg, io.Discard)
	n := a.Nodes()
	a.Graph().Replace(n.InferenceCache, func(*graph.Scope) (func(context.Context) (docinfer.Cache, error), error) {
		return func(context.Context) (docinfer.Cache, error) { return docinfer.NewMemoryCache(), nil }, nil
	})
	a.Graph().Replace(n.DocprocIndex, func(*graph.Scope) (func(context.Context) (runners.Index, error), error) {
		return func(context.Context) (runners.Index, error) {
			return closingIndex{dispatch.NewMemoryIndex(time.Minute)}, nil
		}, nil
	})
	var built []stages.Options
	a.Graph().Replace(n.StageBuilder, func(*graph.Scope) (runners.StageBuilder, error) {
		return func(_ context.Context, opts stages.Options) (stages.Set, error) {
			built = append(built, opts)
			return stages.Set{}, nil
		}, nil
	})

	sys, err := a.Graph().Build(n.Runners)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if err := sys.Get(n.Pipelines).Start(t.Context()); err != nil {
		t.Fatalf("start the pipelines: %v", err)
	}
	set := sys.Get(n.Runners)
	if err := set.Start(t.Context()); err != nil {
		t.Fatalf("start the runners: %v", err)
	}
	t.Cleanup(func() { _ = set.Shutdown(context.Background()) })

	if got, want := set.Names(), []string{"standard@v1", "standard@v2"}; !slices.Equal(got, want) {
		t.Errorf("Names = %v, want %v: one runner per configured profile", got, want)
	}
	if len(built) != 1 {
		t.Fatalf("the stage builder ran %d times, want once", len(built))
	}
	if got, want := built[0].Exclude, []route.Route{"video", "audio"}; !slices.Equal(got, want) {
		t.Errorf("Exclude = %v, want the jobs block's %v", got, want)
	}
	if got, want := built[0].Timeout, cfg.Docproc.Run.Stages.Timeout; got != want {
		t.Errorf("Timeout = %s, want the docproc block's %s", got, want)
	}
	if !built[0].LibreOfficeExec {
		t.Error("LibreOfficeExec = false, want soffice run through the exec runner")
	}
	if got := built[0].LibreOfficeMemory; got != 8<<30 {
		t.Errorf("LibreOfficeMemory = %d, want the docproc block's soffice_memory, 8 GiB", got)
	}
	if _, err := os.Stat(leftover); !os.IsNotExist(err) {
		t.Errorf("Stat of a file left in work_dir = %v, want it removed at Start", err)
	}
	if _, err := os.Stat(cfg.Jobs.WorkDir); err != nil {
		t.Errorf("Stat of work_dir = %v, want the directory kept", err)
	}
}
