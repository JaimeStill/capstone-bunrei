package apptest

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/standards-lab/go-core/graph"
	"github.com/standards-lab/go-core/reactor"
	"github.com/standards-lab/go-storage"
	"github.com/standards-lab/go-storage/storagetest"

	"github.com/JaimeStill/capstone-bunrei/internal/app"
)

// FakeStorage replaces a's object store with a go-storage Store over a
// storagetest fake that has no container until the store's Start ensures
// one, and returns the fake.
func FakeStorage(t *testing.T, a *app.App) *storagetest.Fake {
	t.Helper()
	fake := storagetest.NewFake(storagetest.Options{NoContainer: true})
	a.Graph().Replace(a.Nodes().Storage, func(s *graph.Scope) (*storage.Store, error) {
		return storage.New(fake, s.Use(a.Nodes().Config).Storage), nil
	})
	return fake
}

// RunSet returns the nodes a's Run builds, its roots and the lifecycle
// configuration, followed by extra.
func RunSet(a *app.App, extra ...graph.Ref) []graph.Ref {
	return append(append(a.Roots(), a.Nodes().LifecycleConfig), extra...)
}

// BuildAsRun builds [RunSet] of a and extra, failing the test if the build
// fails.
func BuildAsRun(t *testing.T, a *app.App, extra ...graph.Ref) *graph.System {
	t.Helper()
	sys, err := a.Graph().Build(RunSet(a, extra...)...)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return sys
}

// ObserveRun runs a under a cancelled context and returns the nodes the
// run built, in build order, failing the test unless Run exits 0.
func ObserveRun(t *testing.T, a *app.App) []graph.Ref {
	t.Helper()
	var ran []graph.Ref
	a.Graph().Observe(func(r graph.Ref) { ran = append(ran, r) })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if code := a.Run(ctx, io.Discard); code != 0 {
		t.Fatalf("Run = %d, want 0", code)
	}
	return ran
}

// FixtureReactor defines on a's graph a reactor node named name, ordered
// after the router and given opts, whose reactor ticks hourly and does
// nothing.
func FixtureReactor(a *app.App, name string, opts ...graph.Option) *graph.Node[*reactor.Reactor[time.Time]] {
	opts = append([]graph.Option{graph.After(a.Nodes().Router)}, opts...)
	return a.Graph().Define(name, func(*graph.Scope) (*reactor.Reactor[time.Time], error) {
		return reactor.New(reactor.Every(time.Hour), func(context.Context, time.Time) error {
			return nil
		}, reactor.Options{}), nil
	}, opts...)
}
