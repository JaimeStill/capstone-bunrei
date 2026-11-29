package runners

import (
	"context"
	"fmt"

	"github.com/JaimeStill/capstone-bunrei/pipelines"
)

// Overrides is the read of the prompts each profile sends now, its active prompt overrides'
// instructions in place of the defaults.
type Overrides interface {
	// Resolve returns the prompts the profile name names sends now, and marks each active
	// override it resolves used, in one transaction.
	Resolve(ctx context.Context, name string) (pipelines.Prompts, error)
	// Active returns the prompts the profile name names sends now, and marks nothing.
	Active(ctx context.Context, name string) (pipelines.Prompts, error)
}

// Resolver resolves the runner a profile's prompts run on: it reads the prompts the profile
// sends now through [Overrides], and resolves the runner that sends them through [Set.Resolve],
// reusing the profile's current runner when the prompts are its own and building another when
// they are not. Each replica's Resolver does so on its own, at each resolution. It is safe for
// concurrent use.
type Resolver struct {
	set       *Set
	overrides Overrides
}

// NewResolver returns the Resolver over set and overrides. Construction performs no I/O. A nil
// set or overrides is a wiring defect and panics.
func NewResolver(set *Set, overrides Overrides) *Resolver {
	switch {
	case set == nil:
		panic("runners: NewResolver: nil Set")
	case overrides == nil:
		panic("runners: NewResolver: nil Overrides")
	}
	return &Resolver{set: set, overrides: overrides}
}

// Attempt resolves the runner an attempt of the profile name names, a versioned profile name,
// starts on: the prompts the profile sends now, each active override marked used, and the
// runner that sends them, with its pipeline's resolved docinfer Profile. It returns false, and
// reads and marks nothing, when the Set holds no runner of the profile.
func (r *Resolver) Attempt(ctx context.Context, name string) (Resolved, bool, error) {
	return r.resolve(ctx, name, r.overrides.Resolve)
}

// Current resolves as [Resolver.Attempt] does, and marks nothing used.
func (r *Resolver) Current(ctx context.Context, name string) (Resolved, bool, error) {
	return r.resolve(ctx, name, r.overrides.Active)
}

func (r *Resolver) resolve(ctx context.Context, name string, read func(context.Context, string) (pipelines.Prompts, error)) (Resolved, bool, error) {
	if _, ok := r.set.Runner(name); !ok {
		return Resolved{}, false, nil
	}
	prompts, err := read(ctx, name)
	if err != nil {
		return Resolved{}, true, fmt.Errorf("runners: profile %q: the prompts: %w", name, err)
	}
	return r.set.Resolve(name, prompts)
}
