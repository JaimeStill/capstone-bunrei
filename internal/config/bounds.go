package config

import (
	"fmt"
	"strconv"

	libconfig "github.com/standards-lab/go-core/config"
)

const (
	defaultBoundsVision        = 4
	defaultBoundsTranscription = 32
	defaultBoundsExtraction    = 4
	defaultBoundsEmbeddings    = 4
)

// BoundsConfig is the replica's bounds, the most model requests of each capability it keeps in
// flight, shared by every profile's pipeline: the in-flight cap of Bunrei's bulk key on the
// gateway. Pointer fields distinguish unset from zero.
type BoundsConfig struct {
	Vision        *int `json:"vision"`
	Transcription *int `json:"transcription"`
	Extraction    *int `json:"extraction"`
	Embeddings    *int `json:"embeddings"`
	// Env records the environment-variable names Finalize composed and read.
	Env BoundsEnv `json:"-"`
}

// BoundsEnv holds the environment-variable names of the bounds block.
type BoundsEnv struct {
	Vision        string
	Transcription string
	Extraction    string
	Embeddings    string
}

type bound struct {
	key      string
	dst, src **int
	def      int
	env      *string
}

func (c *BoundsConfig) bounds(src *BoundsConfig) []bound {
	if src == nil {
		src = &BoundsConfig{}
	}
	return []bound{
		{"vision", &c.Vision, &src.Vision, defaultBoundsVision, &c.Env.Vision},
		{"transcription", &c.Transcription, &src.Transcription, defaultBoundsTranscription, &c.Env.Transcription},
		{"extraction", &c.Extraction, &src.Extraction, defaultBoundsExtraction, &c.Env.Extraction},
		{"embeddings", &c.Embeddings, &src.Embeddings, defaultBoundsEmbeddings, &c.Env.Embeddings},
	}
}

// Merge overlays src's set fields onto the receiver.
func (c *BoundsConfig) Merge(src *BoundsConfig) {
	if src == nil {
		return
	}
	for _, b := range c.bounds(src) {
		if *b.src != nil {
			v := **b.src
			*b.dst = &v
		}
	}
}

// Finalize applies the defaults, reads the block's environment overrides (<PREFIX>_BOUNDS_ and
// the key, upper-cased), and validates: each bound at least 1, as docinfer.NewBounds requires.
// An empty prefix composes empty names, which disable the overrides.
func (c *BoundsConfig) Finalize(envPrefix string) error {
	for _, b := range c.bounds(nil) {
		if *b.dst == nil {
			*b.dst = new(b.def)
		}
		*b.env = libconfig.EnvName(envPrefix, "bounds_"+b.key)
		if err := libconfig.SetFromEnv(b.dst, *b.env, strconv.Atoi); err != nil {
			return err
		}
		if **b.dst < 1 {
			return fmt.Errorf("%s must be at least 1, got %d", b.key, **b.dst)
		}
	}
	return nil
}
