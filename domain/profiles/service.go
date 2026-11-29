package profiles

import (
	"context"
	"fmt"

	"github.com/standards-lab/docinfer"

	"github.com/JaimeStill/capstone-bunrei/client"
	"github.com/JaimeStill/capstone-bunrei/runners"
)

// Pipelines is the lookup of the pipelines of the profiles Bunrei serves, as the service started
// them.
type Pipelines interface {
	// Names returns the versioned name of each profile served, in configuration order.
	Names() []string
	// Profile returns the resolved docinfer Profile of the pipeline of the profile name names,
	// and whether it is served.
	Profile(name string) (docinfer.Profile, bool)
}

// Resolver resolves the runner a profile's prompts run on now.
type Resolver interface {
	// Current resolves the prompts the profile name names, a versioned profile name, sends now,
	// marking nothing used, and returns the runner whose pipeline sends them, with that
	// pipeline's resolved docinfer Profile, and whether the replica serves the profile.
	Current(ctx context.Context, name string) (runners.Resolved, bool, error)
}

// Service is ListProfiles, and the lookup of one profile Bunrei serves.
type Service struct {
	pipelines Pipelines
	resolver  Resolver
}

// New constructs the service over pipelines and resolver. Construction performs no I/O. A nil
// dependency is a wiring defect and panics.
func New(pipelines Pipelines, resolver Resolver) *Service {
	switch {
	case pipelines == nil:
		panic("profiles: nil pipelines")
	case resolver == nil:
		panic("profiles: nil resolver")
	}
	return &Service{pipelines: pipelines, resolver: resolver}
}

// List returns each profile Bunrei serves, in configuration order, with the resolved docinfer
// Profile of the pipeline that sends the prompts active now, which the Resolver resolves as an
// attempt start does and marks nothing used; an empty list, never nil, when it serves none. It
// returns the error of a resolution it can't make.
func (s *Service) List(ctx context.Context) ([]client.Profile, error) {
	names := s.pipelines.Names()
	list := make([]client.Profile, 0, len(names))
	for _, name := range names {
		r, ok, err := s.resolver.Current(ctx, name)
		if err != nil {
			return nil, fmt.Errorf("list the profiles: %w", err)
		}
		if ok {
			list = append(list, client.Profile{Name: name, Resolved: r.Profile})
		}
	}
	return list, nil
}

// Profile returns the resolved docinfer Profile of the profile name names, a versioned profile
// name, as the service started it, and whether Bunrei serves it.
func (s *Service) Profile(name string) (docinfer.Profile, bool) {
	return s.pipelines.Profile(name)
}
