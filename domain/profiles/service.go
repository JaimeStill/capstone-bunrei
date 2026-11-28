package profiles

import (
	"github.com/standards-lab/docinfer"

	"github.com/JaimeStill/capstone-bunrei/client"
)

// Pipelines is the lookup of the pipelines of the profiles Bunrei serves.
type Pipelines interface {
	// Names returns the versioned name of each profile served, in configuration order.
	Names() []string
	// Profile returns the resolved docinfer Profile of the pipeline of the profile name names,
	// and whether it is served.
	Profile(name string) (docinfer.Profile, bool)
}

// Service is ListProfiles, and the lookup of one profile Bunrei serves.
type Service struct {
	pipelines Pipelines
}

// New constructs the service over pipelines. Construction performs no I/O. A nil pipelines is a
// wiring defect and panics.
func New(pipelines Pipelines) *Service {
	if pipelines == nil {
		panic("profiles: nil pipelines")
	}
	return &Service{pipelines: pipelines}
}

// List returns each profile Bunrei serves with its pipeline's resolved docinfer Profile, in
// configuration order; an empty list, never nil, when it serves none.
func (s *Service) List() []client.Profile {
	names := s.pipelines.Names()
	list := make([]client.Profile, 0, len(names))
	for _, name := range names {
		if p, ok := s.pipelines.Profile(name); ok {
			list = append(list, client.Profile{Name: name, Resolved: p})
		}
	}
	return list
}

// Profile returns the resolved docinfer Profile of the profile name names, a versioned profile
// name, and whether Bunrei serves it.
func (s *Service) Profile(name string) (docinfer.Profile, bool) {
	return s.pipelines.Profile(name)
}
