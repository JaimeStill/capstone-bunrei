package pipelines

import (
	"context"
	"errors"
	"fmt"

	"github.com/standards-lab/docinfer"
	"github.com/standards-lab/docinfer/profile"
)

// Profile is one profile a [Set] builds a pipeline of: its versioned name, its settings, and the
// go-ai clients its host built for them.
type Profile struct {
	Name     string
	Settings profile.Settings
	Clients  profile.Clients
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
	pipelines map[string]*docinfer.Pipeline
}

// New returns the Set of cfg's profiles, unstarted. A nil Bounds or OpenCache, and two profiles
// of one name, are wiring defects and panic.
func New(cfg Config) *Set {
	if cfg.Bounds == nil {
		panic("pipelines: New: nil Bounds")
	}
	if cfg.OpenCache == nil {
		panic("pipelines: New: nil OpenCache")
	}
	seen := map[string]bool{}
	for _, p := range cfg.Profiles {
		if seen[p.Name] {
			panic(fmt.Sprintf("pipelines: New: profile %q twice", p.Name))
		}
		seen[p.Name] = true
	}
	return &Set{cfg: cfg}
}

// Start opens the cache, resolves each profile's served models through its clients with
// docinfer's profile.Resolve, and builds each profile's pipeline with profile.New over the shared
// Bounds and cache. It returns the joined error of every profile it couldn't resolve or build,
// each naming the profile and, from docinfer, the capability, and holds no pipeline then: a
// replica serves every profile or none. A capability whose endpoint gave no model listing names
// the listing's error too, such as a gateway's refusal of a missing key.
func (s *Set) Start(ctx context.Context) error {
	cache, err := s.cfg.OpenCache(ctx)
	if err != nil {
		return fmt.Errorf("pipelines: open the cache: %w", err)
	}
	built := make(map[string]*docinfer.Pipeline, len(s.cfg.Profiles))
	var errs []error
	for _, p := range s.cfg.Profiles {
		pipeline, err := build(ctx, p, s.cfg.Bounds, cache)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		built[p.Name] = pipeline
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	s.pipelines = built
	return nil
}

func build(ctx context.Context, p Profile, bounds *docinfer.Bounds, cache docinfer.Cache) (*docinfer.Pipeline, error) {
	models, err := profile.Resolve(ctx, p.Settings, p.Clients)
	if err != nil {
		errs := []error{named(p.Name, err)}
		for _, m := range models {
			if m.State == profile.Unchecked && m.Served == "" {
				errs = append(errs, fmt.Errorf("profile %q: %s: endpoint %q's model listing: %w", p.Name, m.Capability, m.Endpoint, m.Listing))
			}
		}
		return nil, errors.Join(errs...)
	}
	pipeline, err := profile.New(profile.Config{
		Settings: p.Settings,
		Clients:  p.Clients,
		Models:   models,
		Bounds:   bounds,
		Cache:    cache,
	})
	if err != nil {
		return nil, named(p.Name, err)
	}
	return pipeline, nil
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
