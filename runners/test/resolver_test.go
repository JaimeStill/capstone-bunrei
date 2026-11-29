package runners_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/standards-lab/docinfer"
	"github.com/standards-lab/docinfer/job"

	"github.com/JaimeStill/capstone-bunrei/pipelines"
	"github.com/JaimeStill/capstone-bunrei/runners"
)

type building struct {
	configured
	mu    sync.Mutex
	built []pipelines.Prompts
	fail  error
}

func (b *building) Build(_ string, p pipelines.Prompts) (*docinfer.Pipeline, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.fail != nil {
		return nil, b.fail
	}
	b.built = append(b.built, p)
	return &docinfer.Pipeline{}, nil
}

func (b *building) builds() []pipelines.Prompts {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]pipelines.Prompts(nil), b.built...)
}

type overrides struct {
	mu           sync.Mutex
	instructions map[string]string
	resolved     []string
	active       []string
	err          error
}

func (o *overrides) set(name, instructions string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if instructions == "" {
		delete(o.instructions, name)
		return
	}
	o.instructions[name] = instructions
}

func (o *overrides) prompts(name string) pipelines.Prompts {
	p := defaults()
	if i, ok := o.instructions[name]; ok {
		p.Vision.Instructions = i
	}
	return p
}

func (o *overrides) Resolve(_ context.Context, name string) (pipelines.Prompts, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.resolved = append(o.resolved, name)
	return o.prompts(name), o.err
}

func (o *overrides) Active(_ context.Context, name string) (pipelines.Prompts, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.active = append(o.active, name)
	return o.prompts(name), o.err
}

func (o *overrides) reads() (resolved, active []string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]string(nil), o.resolved...), append([]string(nil), o.active...)
}

type resolving struct {
	set       *runners.Set
	pipelines *building
	overrides *overrides
	resolver  *runners.Resolver
}

func newResolving(t *testing.T) *resolving {
	t.Helper()
	f := newFixture(t)
	r := &resolving{
		pipelines: &building{configured: configured{"standard@v1", "plain@v1"}},
		overrides: &overrides{instructions: map[string]string{}},
	}
	f.cfg.Pipelines = r.pipelines
	r.set = f.newSet(t)
	if err := r.set.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	r.resolver = runners.NewResolver(r.set, r.overrides)
	return r
}

func (r *resolving) runner(t *testing.T, name string) *job.Runner {
	t.Helper()
	run, ok := r.set.Runner(name)
	if !ok {
		t.Fatalf("Runner(%s) holds none", name)
	}
	return run
}

func (r *resolving) attempt(t *testing.T, name string) runners.Resolved {
	t.Helper()
	got, ok, err := r.resolver.Attempt(t.Context(), name)
	if err != nil || !ok {
		t.Fatalf("Attempt(%s) = %+v, %t, %v; want a served profile's runner", name, got, ok, err)
	}
	return got
}

func TestResolver_ReusesTheStartupRunnerForTheDefaultPrompts(t *testing.T) {
	r := newResolving(t)
	startup := r.runner(t, "standard@v1")

	got := r.attempt(t, "standard@v1")
	if got.Runner != startup {
		t.Error("Attempt under the default prompts returned another runner, want the startup one")
	}
	if b := r.pipelines.builds(); len(b) != 0 {
		t.Errorf("built %d pipelines, want none for the prompts the startup pipeline sends", len(b))
	}
	if resolved, active := r.overrides.reads(); len(resolved) != 1 || resolved[0] != "standard@v1" || len(active) != 0 {
		t.Errorf("reads = resolved %v, active %v; want one marking read of standard@v1", resolved, active)
	}
}

func TestResolver_RebuildsOnADifferenceAndReusesAfter(t *testing.T) {
	r := newResolving(t)
	startup := r.runner(t, "standard@v1")
	plain := r.runner(t, "plain@v1")
	r.overrides.set("standard@v1", "Describe the image tersely.")

	rebuilt := r.attempt(t, "standard@v1")
	if rebuilt.Runner == startup {
		t.Fatal("Attempt under an override returned the startup runner, want a rebuilt one")
	}
	b := r.pipelines.builds()
	if len(b) != 1 || b[0].Vision == nil || *b[0].Vision != (pipelines.Prompt{Instructions: "Describe the image tersely.", Specification: "Use Markdown."}) {
		t.Fatalf("built %+v, want one pipeline over the override's instructions and the specification", b)
	}
	if r.runner(t, "standard@v1") != rebuilt.Runner {
		t.Error("the profile's current runner is not the rebuilt one")
	}
	if r.runner(t, "plain@v1") != plain {
		t.Error("another profile's runner changed")
	}

	if again := r.attempt(t, "standard@v1"); again.Runner != rebuilt.Runner {
		t.Error("a second Attempt under the same override returned another runner, want the rebuilt one reused")
	}
	if b := r.pipelines.builds(); len(b) != 1 {
		t.Errorf("built %d pipelines, want the one", len(b))
	}

	r.overrides.set("standard@v1", "")
	back := r.attempt(t, "standard@v1")
	if back.Runner == rebuilt.Runner {
		t.Error("Attempt after the override's deactivation returned the override's runner")
	}
	if b := r.pipelines.builds(); len(b) != 2 || *b[1].Vision != *defaults().Vision {
		t.Errorf("built %+v, want a second pipeline over the default prompts", b)
	}
}

func TestResolver_AnEarlierAttemptKeepsItsRunner(t *testing.T) {
	r := newResolving(t)
	first := r.attempt(t, "standard@v1")
	held := first.Runner

	r.overrides.set("standard@v1", "Describe the image tersely.")
	second := r.attempt(t, "standard@v1")
	if second.Runner == held {
		t.Fatal("the second attempt resolved the first's runner, want a rebuilt one")
	}
	if first.Runner != held {
		t.Error("the first attempt's resolved runner changed")
	}
}

func TestResolver_ConcurrentResolutionsBuildOnce(t *testing.T) {
	r := newResolving(t)
	r.overrides.set("standard@v1", "Describe the image tersely.")
	r.overrides.set("plain@v1", "Describe the image plainly.")

	const each = 16
	got := make([]runners.Resolved, 2*each)
	errs := make([]error, len(got))
	var wg sync.WaitGroup
	for i := range got {
		name, read := "standard@v1", r.resolver.Attempt
		if i%2 == 1 {
			name = "plain@v1"
		}
		if i%3 == 0 {
			read = r.resolver.Current
		}
		wg.Go(func() {
			var ok bool
			got[i], ok, errs[i] = read(context.Background(), name)
			if !ok && errs[i] == nil {
				errs[i] = errors.New(name + " is not served")
			}
		})
	}
	wg.Wait()

	if err := errors.Join(errs...); err != nil {
		t.Fatalf("resolutions: %v", err)
	}
	for i, g := range got {
		want := got[i%2].Runner
		if g.Runner != want {
			t.Errorf("resolution %d returned another runner than its profile's first", i)
		}
	}
	if got[0].Runner == got[1].Runner {
		t.Error("the two profiles resolved one runner")
	}
	if b := r.pipelines.builds(); len(b) != 2 {
		t.Errorf("built %d pipelines, want one per profile", len(b))
	}
}

func TestResolver_CurrentMarksNothingAndSharesTheRebuild(t *testing.T) {
	r := newResolving(t)
	r.overrides.set("standard@v1", "Describe the image tersely.")

	current, ok, err := r.resolver.Current(t.Context(), "standard@v1")
	if err != nil || !ok {
		t.Fatalf("Current = %t, %v; want the profile's runner", ok, err)
	}
	if resolved, active := r.overrides.reads(); len(resolved) != 0 || len(active) != 1 {
		t.Errorf("reads = resolved %v, active %v; want one read that marks nothing", resolved, active)
	}
	if got := r.attempt(t, "standard@v1"); got.Runner != current.Runner {
		t.Error("an Attempt after Current returned another runner, want the one Current rebuilt")
	}
	if b := r.pipelines.builds(); len(b) != 1 {
		t.Errorf("built %d pipelines, want one", len(b))
	}
}

func TestResolver_AnUnservedProfileReadsNothing(t *testing.T) {
	r := newResolving(t)
	for _, read := range []func(context.Context, string) (runners.Resolved, bool, error){r.resolver.Attempt, r.resolver.Current} {
		if got, ok, err := read(t.Context(), "standard@v9"); ok || err != nil || got.Runner != nil {
			t.Errorf("resolution of standard@v9 = %+v, %t, %v; want none served and no error", got, ok, err)
		}
	}
	if resolved, active := r.overrides.reads(); len(resolved) != 0 || len(active) != 0 {
		t.Errorf("reads = resolved %v, active %v; want none", resolved, active)
	}
}

func TestResolver_ARefusalKeepsTheCurrentRunner(t *testing.T) {
	for _, tc := range []struct {
		name   string
		refuse func(r *resolving, err error)
	}{
		{"the prompts' read", func(r *resolving, err error) { r.overrides.err = err }},
		{"the pipeline's build", func(r *resolving, err error) { r.pipelines.fail = err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newResolving(t)
			startup := r.runner(t, "standard@v1")
			r.overrides.set("standard@v1", "Describe the image tersely.")
			refused := errors.New("refused")
			tc.refuse(r, refused)

			got, ok, err := r.resolver.Attempt(t.Context(), "standard@v1")
			if !errors.Is(err, refused) || !ok || got.Runner != nil {
				t.Errorf("Attempt = %+v, %t, %v; want the refusal for a served profile", got, ok, err)
			}
			if r.runner(t, "standard@v1") != startup {
				t.Error("the current runner changed after a refused resolution")
			}
		})
	}
}

func TestNewResolver_PanicsOnAWiringDefect(t *testing.T) {
	r := newResolving(t)
	for name, build := range map[string]func(){
		"nil Set":       func() { runners.NewResolver(nil, r.overrides) },
		"nil Overrides": func() { runners.NewResolver(r.set, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Errorf("NewResolver with a %s did not panic", name)
				}
			}()
			build()
		})
	}
}
