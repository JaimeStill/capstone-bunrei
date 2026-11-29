package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"strings"

	"github.com/standards-lab/docproc/settings"
	libconfig "github.com/standards-lab/go-core/config"
)

// DocprocConfig is docproc's run settings: one flat JSON object of docproc's settings package's
// keys, such as tool_memory and max_bytes, each a value as that package's Decode reads it, and
// soffice_memory, soffice's memory bound in whole bytes, stages.Options.LibreOfficeMemory. Keys
// holds the merged object, key by key; Finalize decodes it into Run. soffice_memory is the one key
// Bunrei names itself: docproc's settings package is the table of every other.
type DocprocConfig struct {
	Keys map[string]json.RawMessage
	// Run is the decoded settings, assembled in the shapes docproc's stages and dispatch take.
	Run settings.Run
	// Env maps each key an environment variable set to the variable's name.
	Env map[string]string
}

// UnmarshalJSON reads the block's JSON object into Keys.
func (c *DocprocConfig) UnmarshalJSON(data []byte) error {
	return json.Unmarshal(data, &c.Keys)
}

// MarshalJSON writes Keys as the block's JSON object.
func (c DocprocConfig) MarshalJSON() ([]byte, error) {
	return json.Marshal(c.Keys)
}

// Merge overlays src's keys onto the receiver's, key by key, src's winning.
func (c *DocprocConfig) Merge(src *DocprocConfig) {
	if src == nil || len(src.Keys) == 0 {
		return
	}
	if c.Keys == nil {
		c.Keys = map[string]json.RawMessage{}
	}
	maps.Copy(c.Keys, src.Keys)
}

// Finalize reads the block's environment overrides, decodes the keys with docproc's
// settings.Decode, and assembles them into Run. Every variable named <PREFIX>_DOCPROC_ and a key,
// upper-cased, sets that key: its value is read as JSON, or as a JSON string when it isn't JSON,
// so BUNREI_DOCPROC_UNIT_TIMEOUT=10m sets "10m". An empty variable sets nothing, and a variable
// naming no docproc key is refused. A refused value is named by its source, the variable it came
// from or else its key. Decode's refusals stand: every key but concurrency, pdf_dpi, audio_limit,
// and output_writes is required, and a set 0 for concurrency, pdf_dpi, or output_writes is
// refused. soffice_memory is required too, a whole number of zero or more, zero no bound, as
// tool_memory is; Finalize sets it as Run's stages.Options.LibreOfficeMemory. An empty prefix
// disables the overrides.
func (c *DocprocConfig) Finalize(envPrefix string) error {
	if c.Keys == nil {
		c.Keys = map[string]json.RawMessage{}
	}
	c.Env = map[string]string{}
	if prefix := libconfig.EnvName(envPrefix, "docproc"); prefix != "" {
		var errs []error
		for _, kv := range os.Environ() {
			name, value, _ := strings.Cut(kv, "=")
			key, ok := strings.CutPrefix(name, prefix+"_")
			if !ok || key == "" || value == "" {
				continue
			}
			key = strings.ToLower(key)
			if !isDocprocKey(key) {
				errs = append(errs, fmt.Errorf("%s: %q is not one of docproc's settings keys", name, key))
				continue
			}
			c.Keys[key] = envJSON(value)
			c.Env[key] = name
		}
		if err := errors.Join(errs...); err != nil {
			return err
		}
	}
	keys := maps.Clone(c.Keys)
	delete(keys, sofficeMemoryKey)
	data, err := json.Marshal(keys)
	if err != nil {
		return err
	}
	sofficeMemory, sofficeErr := c.sofficeMemory()
	s, err := settings.Decode(data)
	if err != nil {
		return errors.Join(c.sourced(err), sofficeErr)
	}
	if sofficeErr != nil {
		return sofficeErr
	}
	run, err := s.Assemble()
	if err != nil {
		return c.sourced(err)
	}
	run.Stages.LibreOfficeMemory = sofficeMemory
	c.Run = run
	return nil
}

const sofficeMemoryKey = "soffice_memory"

func (c *DocprocConfig) sofficeMemory() (int64, error) {
	source := sofficeMemoryKey
	if name, ok := c.Env[sofficeMemoryKey]; ok {
		source = name
	}
	raw, ok := c.Keys[sofficeMemoryKey]
	if !ok || string(raw) == "null" {
		return 0, fmt.Errorf("required key unset: %s", sofficeMemoryKey)
	}
	var memory int64
	if err := json.Unmarshal(raw, &memory); err != nil {
		if typ, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
			return 0, fmt.Errorf("%s: a JSON %s isn't a whole number", source, typ.Value)
		}
		return 0, fmt.Errorf("%s: %s isn't a whole number", source, raw)
	}
	if memory < 0 {
		return 0, fmt.Errorf("%s: %d is below zero", source, memory)
	}
	return memory, nil
}

func isDocprocKey(key string) bool {
	if key == sofficeMemoryKey {
		return true
	}
	dec := json.NewDecoder(strings.NewReader(fmt.Sprintf(`{%q: null}`, key)))
	dec.DisallowUnknownFields()
	return dec.Decode(&settings.Settings{}) == nil
}

func envJSON(value string) json.RawMessage {
	if json.Valid([]byte(value)) {
		return json.RawMessage(bytes.TrimSpace([]byte(value)))
	}
	quoted, _ := json.Marshal(value)
	return quoted
}

func (c *DocprocConfig) sourced(err error) error {
	refusals := []error{err}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		refusals = joined.Unwrap()
	}
	errs := make([]error, len(refusals))
	for i, refusal := range refusals {
		var ke *settings.KeyError
		if !errors.As(refusal, &ke) {
			errs[i] = refusal
			continue
		}
		names := make([]string, len(ke.Keys))
		for j, key := range ke.Keys {
			names[j] = key
			if name, ok := c.Env[key]; ok {
				names[j] = name
			}
		}
		errs[i] = fmt.Errorf("%s: %s", strings.Join(names, " and "), ke.Reason)
	}
	return errors.Join(errs...)
}
