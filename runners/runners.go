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
	"strings"
	"sync"

	"github.com/standards-lab/docinfer"
	"github.com/standards-lab/docinfer/job"
	"github.com/standards-lab/docproc/dispatch"
	"github.com/standards-lab/docproc/route"
	"github.com/standards-lab/docproc/settings"
	"github.com/standards-lab/docproc/stages"

	"github.com/JaimeStill/capstone-bunrei/pipelines"
)

// Index is docproc's index the dispatcher records its work in, closed when the [Set] shuts down.
type Index interface {
	dispatch.Index
	Close() error
}

// Pipelines is the lookup of each profile's docinfer pipeline, by its versioned name, that the
// [Set] builds a runner over, and the builder of a profile's pipeline over other prompts.
type Pipelines interface {
	// Names returns the versioned name of each profile with a pipeline.
	Names() []string
	// Pipeline returns the pipeline of the profile name names, and whether there is one.
	Pipeline(name string) (*docinfer.Pipeline, bool)
	// Prompts returns the default prompts of the profile name names, which its pipeline sends,
	// and whether the profile is configured.
	Prompts(name string) (pipelines.Prompts, bool)
	// Build returns a new pipeline of the profile name names that sends prompts, listing no
	// model.
	Build(name string, prompts pipelines.Prompts) (*docinfer.Pipeline, error)
}

// Resolved is a profile's job runner and the resolved docinfer Profile of the pipeline it runs:
// the two an attempt starts with, taken together so they can't disagree.
type Resolved struct {
	Runner  *job.Runner
	Profile docinfer.Profile
}

type sent struct {
	vision        string
	transcription string
}

func composed(p pipelines.Prompts) sent {
	var s sent
	if p.Vision != nil {
		s.vision = p.Vision.Compose()
	}
	if p.Transcription != nil {
		s.transcription = p.Transcription.Compose()
	}
	return s
}

type current struct {
	sent     sent
	resolved Resolved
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

// Set is a replica's job runners, one current runner per profile with a pipeline, over one
// dispatcher. Its runners are built by [Set.Start]; before it, and after a failed Start, the Set
// holds none. [Set.Resolve] replaces a profile's current runner when its prompts change. Once
// started, it is safe for concurrent use.
type Set struct {
	cfg        Config
	index      Index
	dispatcher *dispatch.Dispatcher

	mu      sync.Mutex
	current map[string]current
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
// the run settings' stage options with the Config's Exclude, an empty tool Env, and LibreOfficeExec
// set, so every tool, soffice included, runs through the exec runner; logs the stage table;
// refuses a route the stages report missing, naming each with its row's reason, since every route
// not in Exclude is required; opens the index; builds one dispatcher over the stages, the index,
// the content store, and the working directory, under the run settings' limits, release bound,
// and content writes; and builds one runner per pipeline over it. On an error it holds no runner
// and leaves no index open.
func (s *Set) Start(ctx context.Context) error {
	if err := empty(s.cfg.Dir); err != nil {
		return err
	}
	opts := s.cfg.Run.Stages
	opts.Exclude = slices.Clone(s.cfg.Exclude)
	opts.Env = nil
	opts.LibreOfficeExec = true
	set, err := s.cfg.Build(ctx, opts)
	if err != nil {
		return fmt.Errorf("runners: stages: %w", err)
	}
	s.logTable(set)
	if err := missing(set); err != nil {
		return err
	}

	index, err := s.cfg.OpenIndex(ctx)
	if err != nil {
		return fmt.Errorf("runners: index: %w", err)
	}
	d, runners, err := s.build(set, index)
	if err != nil {
		return errors.Join(err, index.Close())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.index, s.dispatcher, s.current = index, d, runners
	return nil
}

func (s *Set) build(set stages.Set, index Index) (*dispatch.Dispatcher, map[string]current, error) {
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
		return nil, nil, fmt.Errorf("runners: dispatcher: %w", err)
	}
	runners := map[string]current{}
	for _, name := range s.cfg.Pipelines.Names() {
		p, ok := s.cfg.Pipelines.Pipeline(name)
		if !ok {
			return nil, nil, fmt.Errorf("runners: profile %q has no pipeline", name)
		}
		prompts, ok := s.cfg.Pipelines.Prompts(name)
		if !ok {
			return nil, nil, fmt.Errorf("runners: profile %q has no prompts", name)
		}
		r, err := s.runner(d, name, p)
		if err != nil {
			return nil, nil, err
		}
		runners[name] = current{sent: composed(prompts), resolved: r}
	}
	return d, runners, nil
}

func (s *Set) runner(d *dispatch.Dispatcher, name string, p *docinfer.Pipeline) (Resolved, error) {
	r, err := job.New(job.Config{Dispatcher: d, Pipeline: p, CheckpointEvery: s.cfg.CheckpointEvery})
	if err != nil {
		return Resolved{}, fmt.Errorf("runners: profile %q: %w", name, err)
	}
	return Resolved{Runner: r, Profile: p.Profile()}, nil
}

// Resolve returns the runner of the profile name names whose pipeline sends prompts, with that
// pipeline's resolved docinfer Profile, and whether the Set holds a runner of the profile. When
// prompts compose, stage by stage, to the text the profile's current runner sends, it returns
// that runner. Otherwise it builds the profile's pipeline over prompts through the Pipelines'
// Build, which lists no model, and a runner over it on the Set's one dispatcher, and makes the
// two the profile's current runner, which later resolutions reuse; a runner an earlier
// resolution returned is unchanged, so an attempt runs to its end on the runner it started with.
// Concurrent resolutions of one profile build at most once for the same prompts. A pipeline or
// runner it can't build leaves the current runner in place.
func (s *Set) Resolve(name string, prompts pipelines.Prompts) (Resolved, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.current[name]
	if !ok {
		return Resolved{}, false, nil
	}
	want := composed(prompts)
	if c.sent == want {
		return c.resolved, true, nil
	}
	p, err := s.cfg.Pipelines.Build(name, prompts)
	if err != nil {
		return Resolved{}, true, fmt.Errorf("runners: profile %q: %w", name, err)
	}
	r, err := s.runner(s.dispatcher, name, p)
	if err != nil {
		return Resolved{}, true, err
	}
	s.current[name] = current{sent: want, resolved: r}
	return r, true, nil
}

func missing(set stages.Set) error {
	var routes []string
	for _, r := range set.Rows {
		if r.State == dispatch.Missing {
			routes = append(routes, fmt.Sprintf("%s (%s)", r.Route, r.Reason))
		}
	}
	if len(routes) == 0 {
		return nil
	}
	return fmt.Errorf("runners: required routes missing, each to be provided or named in jobs.exclude: %s",
		strings.Join(routes, "; "))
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

// Runner returns the current runner of the profile name names, and whether the Set holds it.
func (s *Set) Runner(name string) (*job.Runner, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.current[name]
	return c.resolved.Runner, ok
}

// Names returns the versioned name of each profile the Set holds a runner of, sorted: none before
// a successful Start.
func (s *Set) Names() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Sorted(maps.Keys(s.current))
}

// Shutdown closes the index Start opened, if it opened one.
func (s *Set) Shutdown(context.Context) error {
	if s.index == nil {
		return nil
	}
	return s.index.Close()
}
