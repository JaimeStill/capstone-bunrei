package pipelines

import (
	"context"
	"errors"
	"fmt"

	"github.com/standards-lab/docinfer"
	"github.com/standards-lab/docinfer/profile"
)

// Profile is one profile a [Set] builds a pipeline of: its versioned name, its settings, whose
// vision and transcription prompts are each stage's default instructions, each stage's
// specification, and the go-ai clients its host built for them.
type Profile struct {
	Name          string
	Settings      profile.Settings
	Specification Specification
	Clients       profile.Clients
}

// Specification is a profile's specification for each stage that sends a prompt; empty for a
// stage leaves it out.
type Specification struct {
	Vision        string
	Transcription string
}

// Prompt is a stage's prompt in its two parts: the instructions, then the specification.
type Prompt struct {
	Instructions  string
	Specification string
}

// Compose returns the text docinfer sends as the stage's prompt: the instructions, a blank line,
// and the specification. An empty part is left out with its blank line, and both empty compose
// the empty text, which sends no prompt.
func (p Prompt) Compose() string {
	switch {
	case p.Instructions == "":
		return p.Specification
	case p.Specification == "":
		return p.Instructions
	}
	return p.Instructions + "\n\n" + p.Specification
}

// Prompts is a profile's default prompt for each stage that sends one: its settings' prompt as
// the instructions and its configured specification. A stage the profile doesn't run is nil.
type Prompts struct {
	Vision        *Prompt
	Transcription *Prompt
}

func (p Profile) prompts() Prompts {
	var prompts Prompts
	if v := p.Settings.Vision; v != nil {
		prompts.Vision = &Prompt{Instructions: v.Prompt, Specification: p.Specification.Vision}
	}
	if t := p.Settings.Transcription; t != nil {
		prompts.Transcription = &Prompt{Instructions: t.Prompt, Specification: p.Specification.Transcription}
	}
	return prompts
}

func (p Profile) composed(prompts Prompts) (profile.Settings, error) {
	defaults := p.prompts()
	if (prompts.Vision == nil) != (defaults.Vision == nil) || (prompts.Transcription == nil) != (defaults.Transcription == nil) {
		return profile.Settings{}, fmt.Errorf("profile %q: the prompts name other stages than the profile runs", p.Name)
	}
	s := p.Settings
	if s.Vision != nil {
		v := *s.Vision
		v.Prompt = prompts.Vision.Compose()
		s.Vision = &v
	}
	if s.Transcription != nil {
		t := *s.Transcription
		t.Prompt = prompts.Transcription.Compose()
		s.Transcription = &t
	}
	return s, nil
}

// Config is what [New] builds a [Set] from.
type Config struct {
	// Profiles is the profiles, in the order [Set.Names] lists them.
	Profiles []Profile
	// Bounds is the replica's requests in flight per capability, which every pipeline shares.
	Bounds *docinfer.Bounds
	// OpenCache opens the cache every pipeline shares, once, when the Set starts.
	OpenCache func(context.Context) (docinfer.Cache, error)
}

// Set is the pipelines of a replica's profiles, one per profile, looked up by the profile's
// versioned name. Its pipelines are built by [Set.Start]; before it, and after a failed Start,
// the Set holds none. Once started, it is safe for concurrent use.
type Set struct {
	cfg       Config
	profiles  map[string]Profile
	pipelines map[string]*docinfer.Pipeline
	models    map[string][]profile.Model
	cache     docinfer.Cache
}

// New returns the Set of cfg's profiles, unstarted. A nil Bounds or OpenCache, two profiles of one
// name, and a specification for a stage a profile's settings don't run are wiring defects and
// panic.
func New(cfg Config) *Set {
	if cfg.Bounds == nil {
		panic("pipelines: New: nil Bounds")
	}
	if cfg.OpenCache == nil {
		panic("pipelines: New: nil OpenCache")
	}
	profiles := make(map[string]Profile, len(cfg.Profiles))
	for _, p := range cfg.Profiles {
		if _, ok := profiles[p.Name]; ok {
			panic(fmt.Sprintf("pipelines: New: profile %q twice", p.Name))
		}
		pr := p.prompts()
		if pr.Vision == nil && p.Specification.Vision != "" {
			panic(fmt.Sprintf("pipelines: New: profile %q: a vision specification without vision", p.Name))
		}
		if pr.Transcription == nil && p.Specification.Transcription != "" {
			panic(fmt.Sprintf("pipelines: New: profile %q: a transcription specification without transcription", p.Name))
		}
		profiles[p.Name] = p
	}
	return &Set{cfg: cfg, profiles: profiles}
}

// Start opens the cache; composes each profile's vision and transcription prompts with
// [Prompt.Compose], its settings' prompt the instructions beside its specification; resolves each
// profile's served models through its clients with docinfer's profile.Resolve over the composed
// settings; builds each profile's pipeline with profile.New over them and the shared Bounds and
// cache; and keeps each profile's served models for [Set.Build]. It returns the joined error of
// every profile it couldn't resolve or build, each naming the profile and, from docinfer, the
// capability, and holds no pipeline then: a replica serves every profile or none. A capability
// whose endpoint gave no model listing names the listing's error too, such as a gateway's refusal
// of a missing key.
func (s *Set) Start(ctx context.Context) error {
	cache, err := s.cfg.OpenCache(ctx)
	if err != nil {
		return fmt.Errorf("pipelines: open the cache: %w", err)
	}
	built := make(map[string]*docinfer.Pipeline, len(s.cfg.Profiles))
	resolved := make(map[string][]profile.Model, len(s.cfg.Profiles))
	var errs []error
	for _, p := range s.cfg.Profiles {
		models, err := resolve(ctx, p)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		pipeline, err := s.build(p, p.prompts(), models, cache)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		built[p.Name], resolved[p.Name] = pipeline, models
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	s.pipelines, s.models, s.cache = built, resolved, cache
	return nil
}

func resolve(ctx context.Context, p Profile) ([]profile.Model, error) {
	settings, err := p.composed(p.prompts())
	if err != nil {
		return nil, err
	}
	models, err := profile.Resolve(ctx, settings, p.Clients)
	if err != nil {
		errs := []error{named(p.Name, err)}
		for _, m := range models {
			if m.State == profile.Unchecked && m.Served == "" {
				errs = append(errs, fmt.Errorf("profile %q: %s: endpoint %q's model listing: %w", p.Name, m.Capability, m.Endpoint, m.Listing))
			}
		}
		return nil, errors.Join(errs...)
	}
	return models, nil
}

func (s *Set) build(p Profile, prompts Prompts, models []profile.Model, cache docinfer.Cache) (*docinfer.Pipeline, error) {
	settings, err := p.composed(prompts)
	if err != nil {
		return nil, err
	}
	pipeline, err := profile.New(profile.Config{
		Settings: settings,
		Clients:  p.Clients,
		Models:   models,
		Bounds:   s.cfg.Bounds,
		Cache:    cache,
	})
	if err != nil {
		return nil, named(p.Name, err)
	}
	return pipeline, nil
}

// Build returns a new pipeline of the profile name names whose vision and transcription send
// prompts, each stage's composed with [Prompt.Compose]. It lists no model: it builds with
// docinfer's profile.New over the served models Start resolved, and the Bounds and cache the
// Set's pipelines share, so the pipeline of the profile's default prompts has the resolved
// Profile of the one Start built. The pipeline [Set.Pipeline] returns is unchanged. It refuses a
// profile the Set holds no pipeline of, before Start among them, and prompts that set a stage
// the profile doesn't run or leave out one it runs.
func (s *Set) Build(name string, prompts Prompts) (*docinfer.Pipeline, error) {
	models, ok := s.models[name]
	if !ok {
		return nil, fmt.Errorf("pipelines: profile %q has no pipeline", name)
	}
	return s.build(s.profiles[name], prompts, models, s.cache)
}

func named(name string, err error) error {
	joined, ok := err.(interface{ Unwrap() []error })
	if !ok {
		return fmt.Errorf("profile %q: %w", name, err)
	}
	var errs []error
	for _, e := range joined.Unwrap() {
		errs = append(errs, fmt.Errorf("profile %q: %w", name, e))
	}
	return errors.Join(errs...)
}

// Pipeline returns the pipeline of the profile name names, and whether the Set holds it.
func (s *Set) Pipeline(name string) (*docinfer.Pipeline, bool) {
	p, ok := s.pipelines[name]
	return p, ok
}

// Profile returns the resolved docinfer Profile of the pipeline of the profile name names, and
// whether the Set holds it.
func (s *Set) Profile(name string) (docinfer.Profile, bool) {
	p, ok := s.pipelines[name]
	if !ok {
		return docinfer.Profile{}, false
	}
	return p.Profile(), true
}

// Prompts returns the default prompts of the profile name names, its settings' prompts as the
// instructions and its configured specification, and whether the Set's configuration names it.
// They don't depend on Start.
func (s *Set) Prompts(name string) (Prompts, bool) {
	p, ok := s.profiles[name]
	if !ok {
		return Prompts{}, false
	}
	return p.prompts(), true
}

// Names returns the versioned name of each profile the Set holds a pipeline of, in its
// configuration's order: none before a successful Start.
func (s *Set) Names() []string {
	if s.pipelines == nil {
		return nil
	}
	names := make([]string, 0, len(s.cfg.Profiles))
	for _, p := range s.cfg.Profiles {
		names = append(names, p.Name)
	}
	return names
}
