package runners_test

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/standards-lab/docinfer"
	"github.com/standards-lab/docproc/dispatch"
	"github.com/standards-lab/docproc/route"
	"github.com/standards-lab/docproc/settings"
	"github.com/standards-lab/docproc/stages"

	"github.com/JaimeStill/capstone-bunrei/pipelines"
	"github.com/JaimeStill/capstone-bunrei/runners"
)

type index struct {
	*dispatch.MemoryIndex
	closed int
}

func (x *index) Close() error {
	x.closed++
	return nil
}

type configured []string

func (p configured) Names() []string { return p }

func (p configured) Pipeline(name string) (*docinfer.Pipeline, bool) {
	if !slices.Contains(p, name) {
		return nil, false
	}
	return &docinfer.Pipeline{}, true
}

func (p configured) Prompts(name string) (pipelines.Prompts, bool) {
	if !slices.Contains(p, name) {
		return pipelines.Prompts{}, false
	}
	return defaults(), true
}

func (p configured) Build(string, pipelines.Prompts) (*docinfer.Pipeline, error) {
	return &docinfer.Pipeline{}, nil
}

func defaults() pipelines.Prompts {
	return pipelines.Prompts{Vision: &pipelines.Prompt{Instructions: "Describe the image.", Specification: "Use Markdown."}}
}

type fixture struct {
	cfg   runners.Config
	index *index
	opts  []stages.Options
	log   *bytes.Buffer
}

func newFixture(t *testing.T, names ...string) *fixture {
	t.Helper()
	f := &fixture{index: &index{MemoryIndex: dispatch.NewMemoryIndex(time.Minute)}, log: &bytes.Buffer{}}
	f.cfg = runners.Config{
		Dir: t.TempDir(),
		Run: settings.Run{
			Stages:       stages.Options{Timeout: time.Minute, Env: []string{"FROM_SETTINGS=1"}, LibreOfficeMemory: 8 << 30},
			OutputWrites: 1,
		},
		Exclude: []route.Route{"video"},
		Build: func(_ context.Context, opts stages.Options) (stages.Set, error) {
			f.opts = append(f.opts, opts)
			return stages.Set{
				Tools: []dispatch.Tool{
					{Program: "qpdf", Minimum: "11.0", Version: "11.9", From: "/usr/bin/qpdf"},
					{Program: "gs", Minimum: "10.0", Error: "not found"},
				},
				Rows: []dispatch.Row{
					{Route: "text", State: dispatch.Wired, Stage: dispatch.Identity{Name: "text"}},
					{Route: "video", State: dispatch.Excluded, Reason: "excluded"},
				},
			}, nil
		},
		OpenIndex:       func(context.Context) (runners.Index, error) { return f.index, nil },
		Content:         dispatch.NewMemoryContent(),
		Pipelines:       configured(names),
		CheckpointEvery: 100,
		Logger:          slog.New(slog.NewTextHandler(f.log, nil)),
	}
	return f
}

func (f *fixture) newSet(t *testing.T) *runners.Set {
	t.Helper()
	s, err := runners.New(f.cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return s
}

func TestNew_RefusesAMissingWorkingDirectory(t *testing.T) {
	f := newFixture(t)
	f.cfg.Dir = filepath.Join(t.TempDir(), "absent")

	_, err := runners.New(f.cfg)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("New = %v, want an error matching fs.ErrNotExist", err)
	}
	if !strings.Contains(err.Error(), f.cfg.Dir) {
		t.Errorf("New = %v, want it to name %s", err, f.cfg.Dir)
	}
}

func TestNew_RefusesAFileAsTheWorkingDirectory(t *testing.T) {
	f := newFixture(t)
	f.cfg.Dir = filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(f.cfg.Dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := runners.New(f.cfg)
	if err == nil || !strings.Contains(err.Error(), "is not a directory") {
		t.Errorf("New = %v, want a refusal of a file", err)
	}
}

func TestStart_EmptiesTheWorkingDirectoryAndKeepsIt(t *testing.T) {
	f := newFixture(t)
	dir := f.cfg.Dir
	if err := os.MkdirAll(filepath.Join(dir, "part", "nested"), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"spool", filepath.Join("part", "nested", "page.png")} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("left by a dead process"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := f.newSet(t).Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("the working directory after Start: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("the working directory holds %d entries after Start, want none", len(entries))
	}
}

func TestStart_BuildsTheStagesWithTheExcludedRoutesNoEnvAndExecSoffice(t *testing.T) {
	f := newFixture(t)
	if err := f.newSet(t).Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if len(f.opts) != 1 {
		t.Fatalf("Build ran %d times, want once", len(f.opts))
	}
	opts := f.opts[0]
	if !slices.Equal(opts.Exclude, []route.Route{"video"}) {
		t.Errorf("Exclude = %v, want [video]", opts.Exclude)
	}
	if len(opts.Env) != 0 {
		t.Errorf("Env = %v, want none", opts.Env)
	}
	if opts.Timeout != time.Minute {
		t.Errorf("Timeout = %s, want the run settings' 1m", opts.Timeout)
	}
	if !opts.LibreOfficeExec {
		t.Error("LibreOfficeExec = false, want soffice run through the exec runner")
	}
	if opts.LibreOfficeMemory != 8<<30 {
		t.Errorf("LibreOfficeMemory = %d, want the run settings' 8 GiB", opts.LibreOfficeMemory)
	}
}

func TestStart_RefusesAMissingRouteNamingItsReason(t *testing.T) {
	f := newFixture(t, "standard@v1")
	f.cfg.Build = func(context.Context, stages.Options) (stages.Set, error) {
		return stages.Set{Rows: []dispatch.Row{
			{Route: "text", State: dispatch.Wired, Stage: dispatch.Identity{Name: "text"}},
			{Route: "document", State: dispatch.Missing, Reason: "gs: not found"},
			{Route: "office", State: dispatch.Missing, Reason: "docproc-ooxml: not found"},
			{Route: "video", State: dispatch.Excluded, Reason: "excluded"},
		}}, nil
	}
	opened := false
	f.cfg.OpenIndex = func(context.Context) (runners.Index, error) {
		opened = true
		return f.index, nil
	}
	s := f.newSet(t)

	err := s.Start(t.Context())
	if err == nil {
		t.Fatal("Start = nil, want a refusal of the missing routes")
	}
	if !strings.HasPrefix(err.Error(), "required routes missing") {
		t.Errorf("Start = %v, want it to begin with the refusal, the lifecycle naming the runners", err)
	}
	for _, want := range []string{"document (gs: not found)", "office (docproc-ooxml: not found)", "jobs.exclude"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Start = %v, want it to name %s", err, want)
		}
	}
	if strings.Contains(err.Error(), "video") {
		t.Errorf("Start = %v, want the excluded video route allowed", err)
	}
	if !strings.Contains(f.log.String(), `msg="docproc stage" route=document state=missing reason="gs: not found"`) {
		t.Errorf("log = %q, want the stage table logged before the refusal", f.log.String())
	}
	if opened {
		t.Error("Start opened the index after refusing the routes")
	}
	if got := s.Names(); len(got) != 0 {
		t.Errorf("Names after a refused Start = %v, want none", got)
	}
}

func TestStart_AllowsAnExcludedRoute(t *testing.T) {
	f := newFixture(t, "standard@v1")
	f.cfg.Build = func(context.Context, stages.Options) (stages.Set, error) {
		return stages.Set{Rows: []dispatch.Row{
			{Route: "text", State: dispatch.Wired, Stage: dispatch.Identity{Name: "text"}},
			{Route: "document", State: dispatch.Excluded, Reason: "excluded"},
		}}, nil
	}

	if err := f.newSet(t).Start(t.Context()); err != nil {
		t.Errorf("Start = %v, want an excluded route allowed", err)
	}
}

func TestStart_LogsTheStageTable(t *testing.T) {
	f := newFixture(t)
	if err := f.newSet(t).Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	out := f.log.String()
	for _, want := range []string{
		`msg="docproc tool" program=qpdf version=11.9 minimum=11.0 from=/usr/bin/qpdf`,
		`msg="docproc tool" program=gs version=- minimum=10.0 from="not found"`,
		`msg="docproc stage" route=text state=wired stage=text tools=none`,
		`msg="docproc stage" route=video state=excluded reason=excluded`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log = %q, want a record with %s", out, want)
		}
	}
}

func TestStart_BuildsOneRunnerPerPipeline(t *testing.T) {
	f := newFixture(t, "standard@v2", "standard@v1")
	s := f.newSet(t)
	if got := s.Names(); len(got) != 0 {
		t.Errorf("Names before Start = %v, want none", got)
	}

	if err := s.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if got := s.Names(); !slices.Equal(got, []string{"standard@v1", "standard@v2"}) {
		t.Errorf("Names = %v, want [standard@v1 standard@v2]", got)
	}
	for _, name := range []string{"standard@v1", "standard@v2"} {
		if r, ok := s.Runner(name); !ok || r == nil {
			t.Errorf("Runner(%s) = %v, %t; want a runner", name, r, ok)
		}
	}
	if _, ok := s.Runner("standard@v3"); ok {
		t.Error("Runner(standard@v3) holds one, want none for a profile with no pipeline")
	}
}

func TestStart_FailsOnTheStages(t *testing.T) {
	f := newFixture(t, "standard@v1")
	f.cfg.Build = func(context.Context, stages.Options) (stages.Set, error) {
		return stages.Set{}, stages.ErrRequest
	}
	opened := false
	f.cfg.OpenIndex = func(context.Context) (runners.Index, error) {
		opened = true
		return f.index, nil
	}
	s := f.newSet(t)

	if err := s.Start(t.Context()); !errors.Is(err, stages.ErrRequest) {
		t.Errorf("Start = %v, want the stage builder's error", err)
	}
	if opened {
		t.Error("Start opened the index after the stages failed")
	}
	if got := s.Names(); len(got) != 0 {
		t.Errorf("Names after a failed Start = %v, want none", got)
	}
}

func TestStart_FailsOnTheIndex(t *testing.T) {
	f := newFixture(t, "standard@v1")
	f.cfg.OpenIndex = func(context.Context) (runners.Index, error) {
		return nil, errors.New("unreachable")
	}
	s := f.newSet(t)

	if err := s.Start(t.Context()); err == nil || !strings.Contains(err.Error(), "index: unreachable") {
		t.Errorf("Start = %v, want the index's error", err)
	}
	if got := s.Names(); len(got) != 0 {
		t.Errorf("Names after a failed Start = %v, want none", got)
	}
}

func TestStart_ClosesTheIndexWhenARunnerIsRefused(t *testing.T) {
	f := newFixture(t, "standard@v1")
	f.cfg.CheckpointEvery = 0
	s := f.newSet(t)

	err := s.Start(t.Context())
	if !errors.Is(err, docinfer.ErrRequest) || !strings.Contains(err.Error(), `profile "standard@v1"`) {
		t.Errorf("Start = %v, want job's refusal naming the profile", err)
	}
	if f.index.closed != 1 {
		t.Errorf("the index closed %d times, want once", f.index.closed)
	}
	if got := s.Names(); len(got) != 0 {
		t.Errorf("Names after a failed Start = %v, want none", got)
	}
}

func TestShutdown_ClosesTheIndex(t *testing.T) {
	f := newFixture(t, "standard@v1")
	s := f.newSet(t)
	if err := s.Shutdown(t.Context()); err != nil {
		t.Errorf("Shutdown before Start = %v, want nil", err)
	}
	if err := s.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}

	if err := s.Shutdown(t.Context()); err != nil {
		t.Errorf("Shutdown = %v, want nil", err)
	}
	if f.index.closed != 1 {
		t.Errorf("the index closed %d times, want once", f.index.closed)
	}
}
