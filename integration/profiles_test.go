//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/JaimeStill/capstone-bunrei/integration"
	"github.com/JaimeStill/capstone-bunrei/internal/config"
	"github.com/JaimeStill/capstone-bunrei/internal/config/configtest"
)

func servedProfiles(t *testing.T, profiles ...config.ProfileConfig) string {
	t.Helper()
	b, err := json.Marshal(config.ProfilesConfig(profiles))
	if err != nil {
		t.Fatal(err)
	}
	return "BUNREI_PROFILES=" + string(b)
}

func withoutExtraction(t *testing.T, p config.ProfileConfig) config.ProfileConfig {
	t.Helper()
	var settings map[string]json.RawMessage
	if err := json.Unmarshal(p.Settings, &settings); err != nil {
		t.Fatal(err)
	}
	delete(settings, "extraction")
	b, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	p.Settings = b
	return p
}

func lastSequence(t *testing.T, js jetstream.JetStream, stream string) uint64 {
	t.Helper()
	s, err := js.Stream(context.Background(), stream)
	if err != nil {
		t.Fatalf("stream %s: %v", stream, err)
	}
	info, err := s.Info(context.Background())
	if err != nil {
		t.Fatalf("stream %s info: %v", stream, err)
	}
	return info.State.LastSeq
}

func TestProfiles_StartResolvesEveryProfile(t *testing.T) {
	gateway := integration.ModelGateway(t, integration.Listing...)
	s := integration.Start(t, integration.Options{Gateway: gateway})
	assertReady(t, s.Client())

	reqs := gateway.Requests()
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
	s := integration.Launch(t, integration.Options{Gateway: integration.ModelGateway(t, listing...)})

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
	gateway := integration.ModelGateway(t, integration.Listing...)
	s := integration.Launch(t, integration.Options{Gateway: gateway, Env: []string{"BUNREI_PROFILES=" + string(profiles)}})

	if code := s.Wait(t); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	out := s.Output()
	for _, want := range []string{"config load failed", "standard@v1", "chunk_runes 0 is below 1"} {
		if !strings.Contains(out, want) {
			t.Errorf("output = %q, want it to name %s", out, want)
		}
	}
	if reqs := gateway.Requests(); len(reqs) != 0 {
		t.Errorf("the gateway got %d requests, want none: the setting fails before any", len(reqs))
	}
}
