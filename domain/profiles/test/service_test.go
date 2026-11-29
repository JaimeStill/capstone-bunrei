package profiles_test

import (
	"reflect"
	"testing"

	"github.com/standards-lab/docinfer"

	"github.com/JaimeStill/capstone-bunrei/client"
	"github.com/JaimeStill/capstone-bunrei/domain/profiles"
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

func TestList_EachProfileWithItsResolvedProfileInConfigurationOrder(t *testing.T) {
	got := profiles.New(served()).List()
	want := []client.Profile{
		{Name: "standard@v2", Resolved: resolved("e5-v2", true)},
		{Name: "plain@v1", Resolved: resolved("e5-plain", false)},
		{Name: "standard@v1", Resolved: resolved("e5-v1", true)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("List = %+v, want %+v", got, want)
	}
}

func TestList_NoneServedIsEmptyNotNil(t *testing.T) {
	got := profiles.New(pipelines{}).List()
	if got == nil || len(got) != 0 {
		t.Errorf("List = %#v, want an empty list", got)
	}
}

func TestProfile_LooksUpOneServedProfile(t *testing.T) {
	s := profiles.New(served())
	if got, ok := s.Profile("plain@v1"); !ok || !reflect.DeepEqual(got, resolved("e5-plain", false)) {
		t.Errorf("Profile(plain@v1) = %+v, %t; want its resolved profile", got, ok)
	}
	if _, ok := s.Profile("standard@v9"); ok {
		t.Error("Profile(standard@v9) is served, want it not")
	}
}

func TestNew_PanicsOnNilPipelines(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("New(nil) did not panic")
		}
	}()
	profiles.New(nil)
}
