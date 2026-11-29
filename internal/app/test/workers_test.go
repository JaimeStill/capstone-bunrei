package app_test

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/standards-lab/go-core/event"
	"github.com/standards-lab/go-core/graph"
	"github.com/standards-lab/go-core/reactor"

	"github.com/JaimeStill/capstone-bunrei/internal/app"
	"github.com/JaimeStill/capstone-bunrei/internal/app/apptest"
	"github.com/JaimeStill/capstone-bunrei/internal/config/configtest"
)

func TestGraph_WorkersInTheReactorsAboveWhatTheyRun(t *testing.T) {
	a := app.New(configtest.Config(t), io.Discard)
	n := a.Nodes()

	group, err := a.Graph().Build(n.Reactors)
	if err != nil {
		t.Fatalf("Build of %s: %v", n.Reactors.Name(), err)
	}
	workers := []graph.Ref{n.WorkWorkers, n.DeadLetterWorker}
	for _, w := range workers {
		if !group.Has(w) {
			t.Errorf("a Build of %s does not hold %s; want it a member", n.Reactors.Name(), w.Name())
		}
	}

	sys := apptest.BuildAsRun(t, a)
	for _, w := range workers {
		for _, lower := range []graph.Ref{n.Schema, n.Pipelines, n.Runners, n.Jobs, n.WorkQueue, n.Runtime} {
			if l, u := sys.LayerOf(lower), sys.LayerOf(w); l >= u {
				t.Errorf("%s in layer %d, %s in layer %d; want %s below", lower.Name(), l, w.Name(), u, lower.Name())
			}
		}
	}
	if t.Failed() {
		t.Logf("layers:\n%s", sys)
	}
}

func TestGraph_RunnersReachedThroughTheWorkWorkers(t *testing.T) {
	a := app.New(configtest.Config(t), io.Discard)
	n := a.Nodes()

	if slices.Contains(a.Roots(), graph.Ref(n.Runners)) {
		t.Errorf("Roots = %v, want %s reached through the work workers, not a root", a.Roots(), n.Runners.Name())
	}
	sys, err := a.Graph().Build(n.WorkWorkers)
	if err != nil {
		t.Fatalf("Build of %s: %v", n.WorkWorkers.Name(), err)
	}
	if !sys.Has(n.Runners) {
		t.Errorf("a Build of %s does not hold %s; want the work workers to Use it\nlayers:\n%s", n.WorkWorkers.Name(), n.Runners.Name(), sys)
	}
}

func TestGraph_WorkWorkersRunTheConfiguredMembers(t *testing.T) {
	cfg := configtest.Config(t)
	*cfg.Jobs.Workers = 3
	a := app.New(cfg, io.Discard)

	if got := len(apptest.BuildAsRun(t, a).Get(a.Nodes().WorkWorkers)); got != 3 {
		t.Errorf("work workers = %d members, want the jobs block's 3", got)
	}
}

func TestGraph_WorkersRefuseAPolicyTheQueueRefuses(t *testing.T) {
	cfg := configtest.Config(t)
	*cfg.Jobs.DeadLetterWorker.AckWait = *cfg.Jobs.DeadLetterWorker.AckWait * 10
	a := app.New(cfg, io.Discard)

	_, err := a.Graph().Build(a.Nodes().DeadLetterWorker)
	if err == nil || !strings.Contains(err.Error(), "dead letter worker") || !strings.Contains(err.Error(), "ack wait") {
		t.Errorf("Build = %v, want the dead letter worker's ack wait refused", err)
	}
}

type failingSource struct{ err error }

func (s failingSource) Receive(context.Context, reactor.Func[event.Event]) error { return s.err }

func (failingSource) Ready() bool { return false }

func idle() *reactor.Reactor[event.Event] {
	return reactor.New(reactor.Source[event.Event](idleSource{}), func(context.Context, event.Event) error { return nil }, reactor.Options{})
}

type idleSource struct{}

func (idleSource) Receive(ctx context.Context, _ reactor.Func[event.Event]) error {
	<-ctx.Done()
	return nil
}

func (idleSource) Ready() bool { return true }

func TestMembers_StartReadyAndShutdownTogether(t *testing.T) {
	m := app.Members{idle(), idle(), idle()}
	if m.Ready() {
		t.Error("Ready before Start = true, want false")
	}
	if err := m.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	errs := m.Err()
	if !m.Ready() {
		t.Error("Ready after Start = false, want every member ready")
	}
	if err := m.Shutdown(t.Context()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if m.Ready() {
		t.Error("Ready after Shutdown = true, want false")
	}
	select {
	case err, ok := <-errs:
		if ok {
			t.Errorf("Err yielded %v after a clean drain, want it closed", err)
		}
	case <-time.After(failsafe):
		t.Fatal("Err stayed open after every member drained")
	}
}

func TestMembers_ErrYieldsAMembersFailure(t *testing.T) {
	boom := errors.New("boom")
	failing := reactor.New(reactor.Source[event.Event](failingSource{err: boom}), func(context.Context, event.Event) error { return nil }, reactor.Options{})
	m := app.Members{idle(), failing}
	if err := m.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = m.Shutdown(context.Background()) })

	select {
	case err := <-m.Err():
		if !errors.Is(err, boom) {
			t.Errorf("Err yielded %v, want the failing member's %v", err, boom)
		}
	case <-time.After(failsafe):
		t.Fatal("Err yielded nothing for the failing member")
	}
	if m.Ready() {
		t.Error("Ready with a failed member = true, want false")
	}
}
