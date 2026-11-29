package profiles_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/standards-lab/docinfer"

	"github.com/JaimeStill/capstone-bunrei/client"
	"github.com/JaimeStill/capstone-bunrei/domain/profiles"
	"github.com/JaimeStill/capstone-bunrei/runners"
)

type pipelines struct {
	names    []string
	resolved map[string]docinfer.Profile
}

func (p pipelines) Names() []string { return p.names }

func (p pipelines) Profile(name string) (docinfer.Profile, bool) {
	r, ok := p.resolved[name]
	return r, ok
}

type resolver struct {
	current map[string]docinfer.Profile
	err     error
	asked   []string
}

func (r *resolver) Current(_ context.Context, name string) (runners.Resolved, bool, error) {
	r.asked = append(r.asked, name)
	if r.err != nil {
		return runners.Resolved{}, true, r.err
	}
	p, ok := r.current[name]
	return runners.Resolved{Profile: p}, ok, nil
}

func resolved(model string, extraction bool) docinfer.Profile {
	p := docinfer.Profile{
		Embeddings: docinfer.Identity{Capability: docinfer.CapabilityEmbeddings, Model: model},
		Dimensions: 1024,
	}
	if extraction {
		p.Extraction = &docinfer.Identity{Capability: docinfer.CapabilityExtraction, Model: "openai/gpt-oss-120b"}
	}
	return p
}

func prompted(p docinfer.Profile, prompt string) docinfer.Profile {
	p.Vision = &docinfer.Identity{Capability: docinfer.CapabilityVision, Model: "vision", Settings: `{"prompt":"` + prompt + `"}`}
	return p
}

func served() pipelines {
	return pipelines{
		names: []string{"standard@v2", "plain@v1", "standard@v1"},
		resolved: map[string]docinfer.Profile{
			"standard@v1": resolved("e5-v1", true),
			"standard@v2": resolved("e5-v2", true),
			"plain@v1":    resolved("e5-plain", false),
		},
	}
}

func current() *resolver {
	return &resolver{current: map[string]docinfer.Profile{
		"standard@v1": prompted(resolved("e5-v1", true), "Describe the image tersely."),
		"standard@v2": resolved("e5-v2", true),
		"plain@v1":    resolved("e5-plain", false),
	}}
}

func TestList_EachProfileWithItsCurrentResolutionInConfigurationOrder(t *testing.T) {
	r := current()
	got, err := profiles.New(served(), r).List(t.Context())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	want := []client.Profile{
		{Name: "standard@v2", Resolved: resolved("e5-v2", true)},
		{Name: "plain@v1", Resolved: resolved("e5-plain", false)},
		{Name: "standard@v1", Resolved: prompted(resolved("e5-v1", true), "Describe the image tersely.")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("List = %+v, want %+v", got, want)
	}
	if !reflect.DeepEqual(r.asked, []string{"standard@v2", "plain@v1", "standard@v1"}) {
		t.Errorf("resolved %v, want each profile once, in configuration order", r.asked)
	}
}

func TestList_ReturnsTheResolutionsError(t *testing.T) {
	r := current()
	r.err = errors.New("the database is gone")
	if got, err := profiles.New(served(), r).List(t.Context()); !errors.Is(err, r.err) || got != nil {
		t.Errorf("List = %+v, %v; want the resolution's error", got, err)
	}
}

func TestList_NoneServedIsEmptyNotNil(t *testing.T) {
	got, err := profiles.New(pipelines{}, current()).List(t.Context())
	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("List = %#v, %v; want an empty list", got, err)
	}
}

func TestProfile_LooksUpOneServedProfileAsStarted(t *testing.T) {
	s := profiles.New(served(), current())
	if got, ok := s.Profile("standard@v1"); !ok || !reflect.DeepEqual(got, resolved("e5-v1", true)) {
		t.Errorf("Profile(standard@v1) = %+v, %t; want its startup profile", got, ok)
	}
	if _, ok := s.Profile("standard@v9"); ok {
		t.Error("Profile(standard@v9) is served, want it not")
	}
}

func TestNew_PanicsOnANilDependency(t *testing.T) {
	for name, build := range map[string]func(){
		"pipelines": func() { profiles.New(nil, current()) },
		"resolver":  func() { profiles.New(served(), nil) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Errorf("New with a nil %s did not panic", name)
				}
			}()
			build()
		})
	}
}
