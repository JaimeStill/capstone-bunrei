package config_test

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/standards-lab/go-ai"
	libconfig "github.com/standards-lab/go-core/config"

	"github.com/JaimeStill/capstone-bunrei/internal/config"
	"github.com/JaimeStill/capstone-bunrei/internal/config/configtest"
)

func withProfile() *config.Config {
	cfg := configtest.Minimal()
	cfg.Gateway.Aliases = configtest.Aliases("http://gateway.internal:3000/v1")
	cfg.Profiles = config.ProfilesConfig{configtest.Profile("standard", 1)}
	return cfg
}

func TestGateway_FinalizeDefaults(t *testing.T) {
	cfg := withProfile()
	if err := cfg.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	g := cfg.Gateway
	if got := g.ResponseHeaderTimeout.Duration(); got != 600*time.Second {
		t.Errorf("Gateway.ResponseHeaderTimeout = %s, want 600s", got)
	}
	r := g.Retry
	if *r.MaxAttempts != 3 || r.BaseDelay.Duration() != 500*time.Millisecond || r.MaxDelay.Duration() != 30*time.Second {
		t.Errorf("Gateway.Retry = {%d %s %s}, want {3 500ms 30s}", *r.MaxAttempts, r.BaseDelay, r.MaxDelay)
	}
	if g.Token != "" || g.Env.Token != "" || len(g.Env.Aliases) != 0 {
		t.Errorf("Gateway token %q, env %+v, want none read under the empty prefix", g.Token, g.Env)
	}
}

func TestGateway_FinalizeEnvOverrides(t *testing.T) {
	t.Setenv("BUNREI_GATEWAY_ALIASES_VISION", "http://127.0.0.1:3000/vision/v1")
	t.Setenv("BUNREI_GATEWAY_ALIASES_ROUTER", "http://127.0.0.1:3000/router/v1")
	t.Setenv("BUNREI_GATEWAY_RESPONSE_HEADER_TIMEOUT", "3m")
	t.Setenv("BUNREI_GATEWAY_RETRY_MAX_ATTEMPTS", "5")
	t.Setenv("BUNREI_GATEWAY_RETRY_BASE_DELAY", "1s")
	t.Setenv("BUNREI_GATEWAY_RETRY_MAX_DELAY", "1m")
	t.Setenv("AI_GATEWAY_TOKEN", "consumer-key")

	cfg := withProfile()
	if err := cfg.Finalize("bunrei"); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	g := cfg.Gateway
	if got := g.Aliases["vision"]; got != "http://127.0.0.1:3000/vision/v1" {
		t.Errorf("Gateway.Aliases[vision] = %q, want BUNREI_GATEWAY_ALIASES_VISION's", got)
	}
	if _, ok := g.Aliases["router"]; ok {
		t.Error("Gateway.Aliases holds router, an alias no file names")
	}
	if g.ResponseHeaderTimeout.Duration() != 3*time.Minute {
		t.Errorf("Gateway.ResponseHeaderTimeout = %s, want 3m", g.ResponseHeaderTimeout)
	}
	if r := g.Retry; *r.MaxAttempts != 5 || r.BaseDelay.Duration() != time.Second || r.MaxDelay.Duration() != time.Minute {
		t.Errorf("Gateway.Retry = {%d %s %s}, want {5 1s 1m}", *r.MaxAttempts, r.BaseDelay, r.MaxDelay)
	}
	if g.Token != "consumer-key" {
		t.Errorf("Gateway.Token = %q, want AI_GATEWAY_TOKEN's", g.Token)
	}
	if g.Env.Token != "AI_GATEWAY_TOKEN" || g.Env.Aliases["agent"] != "BUNREI_GATEWAY_ALIASES_AGENT" ||
		g.Env.ResponseHeaderTimeout != "BUNREI_GATEWAY_RESPONSE_HEADER_TIMEOUT" {
		t.Errorf("Gateway.Env = %+v, want the names read", g.Env)
	}
}

func TestGateway_FinalizeRejectsInvalidSettings(t *testing.T) {
	for _, tc := range []struct {
		name, value, want string
	}{
		{"BUNREI_GATEWAY_ALIASES_AUDIO", "agentgateway.lab.internal:443/audio/v1", `aliases "audio"`},
		{"BUNREI_GATEWAY_ALIASES_AUDIO", "ftp://gb10-2/audio", `aliases "audio"`},
		{"BUNREI_GATEWAY_RESPONSE_HEADER_TIMEOUT", "-1s", "response_header_timeout"},
		{"BUNREI_GATEWAY_RESPONSE_HEADER_TIMEOUT", "soon", "BUNREI_GATEWAY_RESPONSE_HEADER_TIMEOUT"},
		{"BUNREI_GATEWAY_RETRY_MAX_ATTEMPTS", "0", "max_attempts"},
		{"BUNREI_GATEWAY_RETRY_BASE_DELAY", "-1s", "base_delay"},
		{"BUNREI_GATEWAY_RETRY_MAX_DELAY", "-1s", "max_delay"},
	} {
		t.Run(tc.name+"="+tc.value, func(t *testing.T) {
			t.Setenv(tc.name, tc.value)

			err := withProfile().Finalize("bunrei")
			if err == nil {
				t.Fatal("Finalize accepted an invalid gateway")
			}
			if !strings.Contains(err.Error(), "gateway:") || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want the gateway block wrap naming %s", err, tc.want)
			}
		})
	}
}

func TestGateway_MergeAddsAliases(t *testing.T) {
	base := &config.Config{}
	base.Gateway.Aliases = map[string]string{"vision": "http://a/v1", "audio": "http://a/v1"}
	base.Gateway.ResponseHeaderTimeout = new(libconfig.Duration(time.Minute))

	overlay := &config.Config{}
	overlay.Gateway.Aliases = map[string]string{"audio": "http://b/v1"}
	base.Merge(overlay)

	want := map[string]string{"vision": "http://a/v1", "audio": "http://b/v1"}
	if !maps.Equal(base.Gateway.Aliases, want) {
		t.Errorf("Gateway.Aliases = %v, want %v", base.Gateway.Aliases, want)
	}
	if base.Gateway.ResponseHeaderTimeout.Duration() != time.Minute {
		t.Errorf("Gateway.ResponseHeaderTimeout = %s, want the base's 1m", base.Gateway.ResponseHeaderTimeout)
	}
}

func TestBounds_FinalizeDefaults(t *testing.T) {
	cfg := configtest.Minimal()
	if err := cfg.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	b := cfg.Bounds
	if *b.Vision != 4 || *b.Transcription != 32 || *b.Extraction != 4 || *b.Embeddings != 4 {
		t.Errorf("Bounds = {%d %d %d %d}, want {4 32 4 4}", *b.Vision, *b.Transcription, *b.Extraction, *b.Embeddings)
	}
	if b.Env != (config.BoundsEnv{}) {
		t.Errorf("Bounds.Env = %+v, want empty under the empty prefix", b.Env)
	}
}

func TestBounds_MergeAndEnvOverride(t *testing.T) {
	t.Setenv("BUNREI_BOUNDS_EMBEDDINGS", "8")

	cfg := configtest.Minimal()
	cfg.Bounds.Vision = new(2)
	overlay := &config.Config{}
	overlay.Bounds.Transcription = new(16)
	cfg.Merge(overlay)
	if err := cfg.Finalize("bunrei"); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	b := cfg.Bounds
	if *b.Vision != 2 || *b.Transcription != 16 || *b.Extraction != 4 || *b.Embeddings != 8 {
		t.Errorf("Bounds = {%d %d %d %d}, want {2 16 4 8}", *b.Vision, *b.Transcription, *b.Extraction, *b.Embeddings)
	}
	if b.Env.Embeddings != "BUNREI_BOUNDS_EMBEDDINGS" {
		t.Errorf("Bounds.Env.Embeddings = %q, want BUNREI_BOUNDS_EMBEDDINGS", b.Env.Embeddings)
	}
}

func TestBounds_FinalizeRejectsABoundBelowOne(t *testing.T) {
	for _, tc := range []struct{ name, value, want string }{
		{"BUNREI_BOUNDS_VISION", "0", "vision"},
		{"BUNREI_BOUNDS_TRANSCRIPTION", "-1", "transcription"},
		{"BUNREI_BOUNDS_EXTRACTION", "four", "BUNREI_BOUNDS_EXTRACTION"},
	} {
		t.Run(tc.name+"="+tc.value, func(t *testing.T) {
			t.Setenv(tc.name, tc.value)

			err := configtest.Minimal().Finalize("bunrei")
			if err == nil || !strings.Contains(err.Error(), "bounds:") || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Finalize = %v, want the bounds block wrap naming %s", err, tc.want)
			}
		})
	}
}

func TestProfiles_FinalizeDecodesTheSettings(t *testing.T) {
	cfg := withProfile()
	if err := cfg.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	p := cfg.Profiles[0]
	if got := p.VersionedName(); got != "standard@v1" {
		t.Errorf("VersionedName = %q, want standard@v1", got)
	}
	s := p.Decoded
	if s.Vision == nil || *s.Vision.LayerWords != 100 || s.Extraction == nil || *s.Extraction.WindowRunes != 100000 {
		t.Errorf("Decoded = %+v, want the settings' vision and extraction", s)
	}
	if *s.Embeddings.ChunkRunes != 8192 || s.Embeddings.Tokenizer != "embedding" {
		t.Errorf("Decoded.Embeddings = %+v, want the settings'", s.Embeddings)
	}
}

func spoiled(settings string, from, to string) json.RawMessage {
	return json.RawMessage(strings.Replace(settings, from, to, 1))
}

func TestProfiles_FinalizeRejectsABadProfile(t *testing.T) {
	for _, tc := range []struct {
		name  string
		spoil func(*config.ProfileConfig)
		want  string
	}{
		{"a name with a capital", func(p *config.ProfileConfig) { p.Name = "Standard" }, `name "Standard"`},
		{"a name with an at sign", func(p *config.ProfileConfig) { p.Name = "standard@v2" }, `name "standard@v2"`},
		{"version 0", func(p *config.ProfileConfig) { p.Version = 0 }, "version must be at least 1"},
		{"no input types", func(p *config.ProfileConfig) { p.InputTypes = nil }, "no input_types"},
		{"no settings", func(p *config.ProfileConfig) { p.Settings = nil }, "no settings"},
		{"an unknown setting", func(p *config.ProfileConfig) {
			p.Settings = spoiled(configtest.ProfileSettings, `"chunk_size"`, `"chunk_tokens": 1, "chunk_size"`)
		}, "chunk_tokens"},
		{"a setting out of range", func(p *config.ProfileConfig) {
			p.Settings = spoiled(configtest.ProfileSettings, `"layer_words": 100`, `"layer_words": -1`)
		}, "vision: layer_words -1 is below 0"},
		{"a setting unset", func(p *config.ProfileConfig) {
			p.Settings = spoiled(configtest.ProfileSettings, `"window_runes": 100000`, `"reasoning": "medium"`)
		}, "extraction: no window_runes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := withProfile()
			tc.spoil(&cfg.Profiles[0])
			err := cfg.Finalize("")
			if err == nil {
				t.Fatal("Finalize accepted the profile")
			}
			if !strings.HasPrefix(err.Error(), "profiles: ") || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want the profiles block wrap naming %s", err, tc.want)
			}
		})
	}
}

func TestProfiles_EnvReadsTheSpecification(t *testing.T) {
	t.Setenv("BUNREI_PROFILES", `[{"name":"fast","version":3,"input_types":{},"settings":`+configtest.ProfileSettings+
		`,"specification":{"vision":"Use Markdown.","transcription":"Spell names as written."}}]`)

	cfg := withProfile()
	if err := cfg.Finalize("bunrei"); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	want := config.SpecificationConfig{Vision: "Use Markdown.", Transcription: "Spell names as written."}
	if got := cfg.Profiles[0].Specification; got != want {
		t.Errorf("Specification = %+v, want %+v", got, want)
	}
	if got := cfg.Profiles[0].Decoded.Vision.Prompt; got != "Describe the image." {
		t.Errorf("Decoded.Vision.Prompt = %q, want the settings' prompt, the default instructions, alone", got)
	}

	t.Setenv("BUNREI_PROFILES", `[{"name":"fast","version":3,"input_types":{},"settings":`+configtest.ProfileSettings+
		`,"specification":{"extraction":"Be brief."}}]`)
	if err := withProfile().Finalize("bunrei"); err == nil || !strings.Contains(err.Error(), "extraction") {
		t.Errorf("Finalize = %v, want BUNREI_PROFILES refused for a stage the specification doesn't name", err)
	}
}

func without(t *testing.T, stage string) json.RawMessage {
	t.Helper()
	var settings map[string]json.RawMessage
	if err := json.Unmarshal([]byte(configtest.ProfileSettings), &settings); err != nil {
		t.Fatal(err)
	}
	delete(settings, stage)
	data, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestProfiles_FinalizeRejectsASpecificationForAStageNotRun(t *testing.T) {
	for _, tc := range []struct {
		stage string
		spec  config.SpecificationConfig
	}{
		{"vision", config.SpecificationConfig{Vision: "Use Markdown."}},
		{"transcription", config.SpecificationConfig{Transcription: "Spell names as written."}},
	} {
		t.Run(tc.stage, func(t *testing.T) {
			cfg := withProfile()
			p := &cfg.Profiles[0]
			p.Settings = without(t, tc.stage)
			p.Specification = tc.spec
			err := cfg.Finalize("")
			want := "profiles: standard@v1: specification: " + tc.stage + ": the profile's settings run no " + tc.stage
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("Finalize = %v, want %s", err, want)
			}
		})
	}
}

func TestProfiles_FinalizeAcceptsAnEmptySpecificationForAStageNotRun(t *testing.T) {
	cfg := withProfile()
	cfg.Profiles[0].Settings = without(t, "transcription")
	cfg.Profiles[0].Specification = config.SpecificationConfig{Vision: "Use Markdown."}
	if err := cfg.Finalize(""); err != nil {
		t.Errorf("Finalize: %v, want a vision specification accepted beside no transcription", err)
	}
}

func TestProfiles_FinalizeBoundsBatchBytes(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  string
	}{
		{"786432", ""},
		{"786433", "profiles: standard@v1: settings: batch_bytes 786433 is over 786432 (768 KiB): set it to at most 786432"},
	} {
		t.Run(tc.value, func(t *testing.T) {
			cfg := withProfile()
			cfg.Profiles[0].Settings = spoiled(configtest.ProfileSettings, `"batch_bytes": 524288`, `"batch_bytes": `+tc.value)
			err := cfg.Finalize("")
			switch {
			case tc.want == "" && err != nil:
				t.Errorf("Finalize: %v, want batch_bytes %s accepted", err, tc.value)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Errorf("Finalize = %v, want %s", err, tc.want)
			}
		})
	}
}

func TestProfiles_FinalizeRejectsAVersionedNameTwice(t *testing.T) {
	cfg := withProfile()
	cfg.Profiles = append(cfg.Profiles, configtest.Profile("standard", 2), configtest.Profile("standard", 1))
	err := cfg.Finalize("")
	if err == nil || !strings.Contains(err.Error(), "standard@v1: another profile has the versioned name") {
		t.Errorf("Finalize = %v, want standard@v1 refused as another profile's", err)
	}
}

func TestProfiles_FinalizeRejectsAnEndpointNoAliasNames(t *testing.T) {
	cfg := withProfile()
	delete(cfg.Gateway.Aliases, "agent")
	delete(cfg.Gateway.Aliases, "embedding")
	err := cfg.Finalize("")
	if err == nil {
		t.Fatal("Finalize accepted endpoints the gateway has no alias for")
	}
	for _, want := range []string{
		`profiles: standard@v1: extraction: endpoint "agent" is not one of the gateway's aliases`,
		`profiles: standard@v1: embeddings: tokenizer "embedding" is not one of the gateway's aliases`,
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %v, want %s", err, want)
		}
	}
}

func TestProfiles_EnvReplacesTheList(t *testing.T) {
	profiles, err := json.Marshal(config.ProfilesConfig{configtest.Profile("fast", 3)})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("BUNREI_PROFILES", string(profiles))

	cfg := withProfile()
	if err := cfg.Finalize("bunrei"); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if len(cfg.Profiles) != 1 || cfg.Profiles[0].VersionedName() != "fast@v3" {
		t.Errorf("Profiles = %+v, want BUNREI_PROFILES's fast@v3 alone", cfg.Profiles)
	}
	if cfg.Profiles[0].TranscriptionMode != ai.TranscribeChat || cfg.Profiles[0].Decoded.Vision == nil {
		t.Errorf("Profiles[0] = %+v, want its mode and settings decoded", cfg.Profiles[0])
	}

	t.Setenv("BUNREI_PROFILES", `[{"name":"fast","version":3,"tier":"gold"}]`)
	if err := withProfile().Finalize("bunrei"); err == nil || !strings.Contains(err.Error(), "BUNREI_PROFILES") {
		t.Errorf("Finalize = %v, want BUNREI_PROFILES refused for a member no profile names", err)
	}
}

func TestProfiles_MergeReplacesTheList(t *testing.T) {
	base := withProfile()
	base.Merge(&config.Config{})
	if len(base.Profiles) != 1 {
		t.Fatalf("Profiles = %+v, want the base's under an overlay with none", base.Profiles)
	}
	overlay := &config.Config{Profiles: config.ProfilesConfig{configtest.Profile("fast", 1), configtest.Profile("deep", 1)}}
	base.Merge(overlay)
	if len(base.Profiles) != 2 || base.Profiles[0].Name != "fast" || base.Profiles[1].Name != "deep" {
		t.Errorf("Profiles = %+v, want the overlay's whole", base.Profiles)
	}
}

func TestConfig_BaseFileServesTheStartingProfile(t *testing.T) {
	cfg, err := loadDevelopment(t)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var names []string
	for _, p := range cfg.Profiles {
		names = append(names, p.VersionedName())
	}
	if !slices.Contains(names, "standard@v1") {
		t.Errorf("Profiles = %v, want standard@v1, the profile the README's examples and the live tier name", names)
	}
}

func TestConfig_DevelopmentFilesNameNoSpecification(t *testing.T) {
	cfg, err := loadDevelopment(t)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Profiles) == 0 {
		t.Fatal("the development configuration names no profile")
	}
	for _, p := range cfg.Profiles {
		if p.Specification != (config.SpecificationConfig{}) {
			t.Errorf("%s names the specification %+v, want none, so it sends its settings' prompts alone",
				p.VersionedName(), p.Specification)
		}
	}
}
