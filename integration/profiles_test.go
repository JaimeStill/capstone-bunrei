//go:build integration

package integration_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/JaimeStill/capstone-bunrei/integration"
	"github.com/JaimeStill/capstone-bunrei/internal/config"
	"github.com/JaimeStill/capstone-bunrei/internal/config/configtest"
)

func TestProfiles_StartResolvesEveryProfile(t *testing.T) {
	torii := integration.Torii(t, integration.Listing...)
	s := integration.Start(t, integration.Options{Gateway: torii})
	assertReady(t, s.Client())

	reqs := torii.Requests()
	if len(reqs) == 0 {
		t.Fatal("the gateway got no request; want each capability's model listing")
	}
	for _, r := range reqs {
		if r.Method != http.MethodGet || r.Path != "/v1/models" {
			t.Errorf("the gateway got %s %s, want only model listings at startup", r.Method, r.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer "+integration.Token {
			t.Errorf("a listing's Authorization = %q, want the consumer key from AI_GATEWAY_TOKEN", got)
		}
	}
	if code := s.Stop(t); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
}

func TestProfiles_AnUnresolvableProfileFailsTheStart(t *testing.T) {
	var listing []string
	for _, entry := range integration.Listing {
		if !strings.Contains(entry, `"id":"agent"`) {
			listing = append(listing, entry)
		}
	}
	s := integration.Launch(t, integration.Options{Gateway: integration.Torii(t, listing...)})

	if code := s.Wait(t); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	out := s.Output()
	for _, want := range []string{"service failed", `profile \"standard@v1\"`, "extraction: endpoint", "agent"} {
		if !strings.Contains(out, want) {
			t.Errorf("output = %q, want it to name %s", out, want)
		}
	}
	if strings.Contains(out, "server ready") {
		t.Error("the service went ready with a profile it couldn't resolve")
	}
}

func TestProfiles_ABadSettingFailsBeforeAnyRequest(t *testing.T) {
	p := configtest.Profile("standard", 1)
	p.Settings = json.RawMessage(strings.Replace(configtest.ProfileSettings, `"chunk_runes": 8192`, `"chunk_runes": 0`, 1))
	profiles, err := json.Marshal(config.ProfilesConfig{p})
	if err != nil {
		t.Fatal(err)
	}
	torii := integration.Torii(t, integration.Listing...)
	s := integration.Launch(t, integration.Options{Gateway: torii, Env: []string{"BUNREI_PROFILES=" + string(profiles)}})

	if code := s.Wait(t); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	out := s.Output()
	for _, want := range []string{"config load failed", "standard@v1", "chunk_runes 0 is below 1"} {
		if !strings.Contains(out, want) {
			t.Errorf("output = %q, want it to name %s", out, want)
		}
	}
	if reqs := torii.Requests(); len(reqs) != 0 {
		t.Errorf("the gateway got %d requests, want none: the setting fails before any", len(reqs))
	}
}
