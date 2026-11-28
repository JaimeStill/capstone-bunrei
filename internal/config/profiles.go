package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/standards-lab/docinfer/profile"
	"github.com/standards-lab/go-ai"
	libconfig "github.com/standards-lab/go-core/config"
)

var profileName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// ProfilesConfig is the processing profiles Bunrei serves, in the order ListProfiles lists them.
// A file's list replaces the list beneath it whole, and so does <PREFIX>_PROFILES, a JSON array
// of profiles.
type ProfilesConfig []ProfileConfig

// ProfileConfig is one processing profile: its name, lowercase letters and digits in words joined
// by hyphens, and its version, at least 1, which together make the versioned name a request names,
// such as standard@v1; the client settings the profile's go-ai clients are built with, the
// transcription client's transcription_mode, route or chat, route when unset, and the embeddings'
// input_types, the embedding model card's input-type conventions, go-ai's EmbeddingProfile's
// input_types, required, {} declaring none; and settings, docinfer's profile package's Settings as
// JSON. Finalize decodes Settings into Decoded.
type ProfileConfig struct {
	Name              string                              `json:"name"`
	Version           int                                 `json:"version"`
	TranscriptionMode ai.TranscriptionMode                `json:"transcription_mode"`
	InputTypes        map[ai.InputType]ai.InputConvention `json:"input_types"`
	Settings          json.RawMessage                     `json:"settings"`
	Decoded           profile.Settings                    `json:"-"`
}

// VersionedName is the name a request names the profile by: its name, an at sign, a v, and its
// version, such as standard@v1.
func (p ProfileConfig) VersionedName() string {
	return fmt.Sprintf("%s@v%d", p.Name, p.Version)
}

// Merge replaces the receiver with src when src is set.
func (c *ProfilesConfig) Merge(src ProfilesConfig) {
	if src != nil {
		*c = src
	}
}

// Finalize reads <PREFIX>_PROFILES, which replaces the list whole, and validates each profile:
// its name and version, its versioned name unique among the profiles, its input_types set, and
// its settings, which docinfer's profile.Decode decodes and validates, refusing a member Settings
// doesn't name. An empty prefix composes an empty name, which disables the override. Whether each
// capability's endpoint is a gateway alias is [Config.Finalize]'s check.
func (c *ProfilesConfig) Finalize(envPrefix string) error {
	if name := libconfig.EnvName(envPrefix, "profiles"); name != "" {
		if v, ok := os.LookupEnv(name); ok {
			var profiles ProfilesConfig
			dec := json.NewDecoder(strings.NewReader(v))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&profiles); err != nil {
				return fmt.Errorf("%s: not a JSON array of profiles: %w", name, err)
			}
			*c = profiles
		}
	}
	seen := map[string]bool{}
	var errs []error
	for i := range *c {
		p := &(*c)[i]
		if err := p.finalize(); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p.VersionedName(), err))
			continue
		}
		if seen[p.VersionedName()] {
			errs = append(errs, fmt.Errorf("%s: another profile has the versioned name", p.VersionedName()))
		}
		seen[p.VersionedName()] = true
	}
	return errors.Join(errs...)
}

func (p *ProfileConfig) finalize() error {
	var errs []error
	if !profileName.MatchString(p.Name) {
		errs = append(errs, fmt.Errorf("name %q is not lowercase letters and digits in words joined by hyphens", p.Name))
	}
	if p.Version < 1 {
		errs = append(errs, fmt.Errorf("version must be at least 1, got %d", p.Version))
	}
	if p.InputTypes == nil {
		errs = append(errs, errors.New(`no input_types: declare the embedding model's input-type conventions, such as {"document":{"prefix":"passage: "},"query":{"prefix":"query: "}}, or {} for none`))
	}
	if len(p.Settings) == 0 {
		errs = append(errs, errors.New("no settings"))
	} else if s, err := profile.Decode(p.Settings); err != nil {
		errs = append(errs, fmt.Errorf("settings: %w", err))
	} else {
		p.Decoded = s
	}
	return errors.Join(errs...)
}
