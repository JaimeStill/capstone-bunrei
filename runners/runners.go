package runners

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/standards-lab/docinfer"
	"github.com/standards-lab/docinfer/job"
	"github.com/standards-lab/docproc/dispatch"
	"github.com/standards-lab/docproc/route"
	"github.com/standards-lab/docproc/settings"
	"github.com/standards-lab/docproc/stages"
)

// Index is docproc's index the dispatcher records its work in, closed when the [Set] shuts down.
type Index interface {
	dispatch.Index
	Close() error
}

// Pipelines is the lookup of each profile's docinfer pipeline, by its versioned name, that the
// [Set] builds a runner over.
type Pipelines interface {
	// Names returns the versioned name of each profile with a pipeline.
	Names() []string
	// Pipeline returns the pipeline of the profile name names, and whether there is one.
	Pipeline(name string) (*docinfer.Pipeline, bool)
}

// StageBuilder builds docproc's stages under opts, as stages.Build does over the host's tools.
type StageBuilder func(ctx context.Context, opts stages.Options) (stages.Set, error)

// Config is what [New] builds a [Set] from.
type Config struct {
	// Dir is the working directory the dispatcher works under. It must exist.
	Dir string
	// Run is docproc's assembled run settings: the stages' options, and the dispatcher's limits,
	// release bound, and content writes.
	Run settings.Run
	// Exclude is the routes the replica builds no stage for.
	Exclude []route.Route
	// Build builds the stages, once, when the Set starts.
	Build StageBuilder
	// OpenIndex opens docproc's index, once, when the Set starts.
	OpenIndex func(context.Context) (Index, error)
	// Content is docproc's content store.
	Content dispatch.Content
	// Pipelines is each profile's pipeline; the Set builds a runner for each one it names.
	Pipelines Pipelines
	// CheckpointEvery is the messages between a job's checkpoints: job.Config.CheckpointEvery.
	CheckpointEvery int
	// Logger receives the stage table.
	Logger *slog.Logger
}

// Set is a replica's job runners, one per profile with a pipeline, over one dispatcher. Its
// runners are built by [Set.Start]; before it, and after a failed Start, the Set holds none. Once
// started, it is safe for concurrent use.
type Set struct {
	cfg     Config
	index   Index
	runners map[string]*job.Runner
}

// New returns the Set of cfg, unstarted, its working directory made absolute. It refuses a Dir
// that doesn't exist or isn't a directory, naming it. A nil Build, OpenIndex, Content, Pipelines,
// or Logger is a wiring defect and panics.
func New(cfg Config) (*Set, error) {
	switch {
	case cfg.Build == nil:
		panic("runners: New: nil Build")
	case cfg.OpenIndex == nil:
		panic("runners: New: nil OpenIndex")
	case cfg.Content == nil:
		panic("runners: New: nil Content")
	case cfg.Pipelines == nil:
		panic("runners: New: nil Pipelines")
	case cfg.Logger == nil:
		panic("runners: New: nil Logger")
	}
	dir, err := filepath.Abs(cfg.Dir)
	if err != nil {
		return nil, fmt.Errorf("runners: working directory %q: %w", cfg.Dir, err)
	}
	info, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, fmt.Errorf("runners: working directory %q doesn't exist: %w", cfg.Dir, err)
	case err != nil:
		return nil, fmt.Errorf("runners: working directory %q: %w", cfg.Dir, err)
	case !info.IsDir():
		return nil, fmt.Errorf("runners: working directory %q is not a directory", cfg.Dir)
	}
	cfg.Dir = dir
	return &Set{cfg: cfg}, nil
}

// Start empties the working directory's contents, keeping the directory; builds the stages from
// the run settings' stage options with the Config's Exclude and an empty tool Env; logs the stage
// table; opens the index; builds one dispatcher over the stages, the index, the content store,
// and the working directory, under the run settings' limits, release bound, and content writes;
// and builds one runner per pipeline over it. It requires no route. On an error it holds no
// runner and leaves no index open.
func (s *Set) Start(ctx context.Context) error {
	if err := empty(s.cfg.Dir); err != nil {
		return err
	}
	opts := s.cfg.Run.Stages
	opts.Exclude = slices.Clone(s.cfg.Exclude)
	opts.Env = nil
	set, err := s.cfg.Build(ctx, opts)
	if err != nil {
		return fmt.Errorf("runners: stages: %w", err)
	}
	s.logTable(set)

	index, err := s.cfg.OpenIndex(ctx)
	if err != nil {
		return fmt.Errorf("runners: index: %w", err)
	}
	runners, err := s.build(set, index)
	if err != nil {
		return errors.Join(err, index.Close())
	}
	s.index, s.runners = index, runners
	return nil
}

func (s *Set) build(set stages.Set, index Index) (map[string]*job.Runner, error) {
	run := s.cfg.Run
	d, err := dispatch.New(dispatch.Config{
		Stages:  set.Stages,
		Index:   index,
		Content: s.cfg.Content,
		Dir:     s.cfg.Dir,
		Limits:  run.Limits,
		Inspect: set.Inspect,
		Puts:    run.OutputWrites,
		Release: run.Release,
	})
	if err != nil {
		return nil, fmt.Errorf("runners: dispatcher: %w", err)
	}
	runners := map[string]*job.Runner{}
	for _, name := range s.cfg.Pipelines.Names() {
		p, ok := s.cfg.Pipelines.Pipeline(name)
		if !ok {
			return nil, fmt.Errorf("runners: profile %q has no pipeline", name)
		}
		r, err := job.New(job.Config{Dispatcher: d, Pipeline: p, CheckpointEvery: s.cfg.CheckpointEvery})
		if err != nil {
			return nil, fmt.Errorf("runners: profile %q: %w", name, err)
		}
		runners[name] = r
	}
	return runners, nil
}

func empty(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("runners: emptying the working directory: %w", err)
	}
	var errs []error
	for _, e := range entries {
		errs = append(errs, os.RemoveAll(filepath.Join(dir, e.Name())))
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("runners: emptying the working directory: %w", err)
	}
	return nil
}

func (s *Set) logTable(set stages.Set) {
	for _, t := range set.Tools {
		version, from := t.Version, t.From
		if t.Error != "" {
			version, from = "-", t.Error
		}
		s.cfg.Logger.Info("docproc tool", "program", t.Program, "version", version, "minimum", t.Minimum, "from", from)
	}
	for _, r := range set.Rows {
		if r.State != dispatch.Wired {
			s.cfg.Logger.Info("docproc stage", "route", r.Route, "state", r.State, "reason", r.Reason)
			continue
		}
		tools := r.Tools
		if tools == "" {
			tools = "none"
		}
		s.cfg.Logger.Info("docproc stage", "route", r.Route, "state", r.State, "stage", r.Stage.Name, "tools", tools)
	}
}

// Runner returns the runner of the profile name names, and whether the Set holds it.
func (s *Set) Runner(name string) (*job.Runner, bool) {
	r, ok := s.runners[name]
	return r, ok
}

// Names returns the versioned name of each profile the Set holds a runner of, sorted: none before
// a successful Start.
func (s *Set) Names() []string {
	return slices.Sorted(maps.Keys(s.runners))
}

// Shutdown closes the index Start opened, if it opened one.
func (s *Set) Shutdown(context.Context) error {
	if s.index == nil {
		return nil
	}
	return s.index.Close()
}
