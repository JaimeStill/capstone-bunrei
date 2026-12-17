package config

import (
	"fmt"
	"maps"
	"net/url"
	"os"
	"slices"
	"strconv"
	"time"

	libconfig "github.com/standards-lab/go-core/config"
)

const (
	defaultGatewayResponseHeaderTimeout = 600 * time.Second
	defaultGatewayRetryAttempts         = 3
	defaultGatewayRetryBaseDelay        = 500 * time.Millisecond
	defaultGatewayRetryMaxDelay         = 30 * time.Second

	gatewayTokenVariable = "AI_GATEWAY_TOKEN"
)

// GatewayConfig is how Bunrei reaches the model gateway, agentgateway, which it speaks Chat
// Completions to. Aliases maps each alias a profile's capability names as its endpoint, or its
// embeddings name as their tokenizer, to the alias's base URL, such as
// https://agentgateway.lab.internal/vision/v1. ResponseHeaderTimeout is the transport's wait for a
// reply's header, 0 waiting for as long as the reply takes; a reply that isn't streamed, as
// docinfer's aren't, sends its header with the whole reply, so it bounds each model request. Retry
// is go-ai's retry policy for a request the gateway may answer later, such as one its request
// bucket refuses. Token is Bunrei's consumer key, sent as the bearer token of every request; no
// file carries it, and Finalize reads it from AI_GATEWAY_TOKEN. Pointer fields distinguish unset
// from zero.
type GatewayConfig struct {
	Aliases               map[string]string   `json:"aliases"`
	ResponseHeaderTimeout *libconfig.Duration `json:"response_header_timeout"`
	Retry                 GatewayRetry        `json:"retry"`
	Token                 string              `json:"-"`
	// Env records the environment-variable names Finalize composed and read.
	Env GatewayEnv `json:"-"`
}

// GatewayRetry is the gateway's retry policy, go-ai's ai.RetryPolicy: the most attempts a
// request takes, and the base and largest delay between two of them.
type GatewayRetry struct {
	MaxAttempts *int                `json:"max_attempts"`
	BaseDelay   *libconfig.Duration `json:"base_delay"`
	MaxDelay    *libconfig.Duration `json:"max_delay"`
}

// GatewayEnv holds the environment-variable names of the gateway block. Aliases holds one name
// per alias a file names, by alias.
type GatewayEnv struct {
	Aliases               map[string]string
	ResponseHeaderTimeout string
	MaxAttempts           string
	BaseDelay             string
	MaxDelay              string
	Token                 string
}

// Merge overlays src's set fields onto the receiver; src's aliases are added to the receiver's,
// src's winning.
func (c *GatewayConfig) Merge(src *GatewayConfig) {
	if src == nil {
		return
	}
	if len(src.Aliases) > 0 {
		if c.Aliases == nil {
			c.Aliases = map[string]string{}
		}
		maps.Copy(c.Aliases, src.Aliases)
	}
	if src.ResponseHeaderTimeout != nil {
		v := *src.ResponseHeaderTimeout
		c.ResponseHeaderTimeout = &v
	}
	if src.Retry.MaxAttempts != nil {
		v := *src.Retry.MaxAttempts
		c.Retry.MaxAttempts = &v
	}
	if src.Retry.BaseDelay != nil {
		v := *src.Retry.BaseDelay
		c.Retry.BaseDelay = &v
	}
	if src.Retry.MaxDelay != nil {
		v := *src.Retry.MaxDelay
		c.Retry.MaxDelay = &v
	}
}

// Finalize applies the defaults, reads the block's environment overrides, and validates: each
// alias's base URL is an absolute http or https URL, the response header timeout is not
// negative, the retry's attempts are at least 1, and its delays are not negative. An alias's
// override, <PREFIX>_GATEWAY_ALIASES_<ALIAS>, is read only for an alias a file names. The token
// is read from AI_GATEWAY_TOKEN, outside the prefix. An empty prefix composes empty names, which
// disable the overrides, the token's included.
func (c *GatewayConfig) Finalize(envPrefix string) error {
	if c.ResponseHeaderTimeout == nil {
		c.ResponseHeaderTimeout = new(libconfig.Duration(defaultGatewayResponseHeaderTimeout))
	}
	if c.Retry.MaxAttempts == nil {
		c.Retry.MaxAttempts = new(defaultGatewayRetryAttempts)
	}
	if c.Retry.BaseDelay == nil {
		c.Retry.BaseDelay = new(libconfig.Duration(defaultGatewayRetryBaseDelay))
	}
	if c.Retry.MaxDelay == nil {
		c.Retry.MaxDelay = new(libconfig.Duration(defaultGatewayRetryMaxDelay))
	}
	c.Env.Aliases = map[string]string{}
	for _, alias := range slices.Sorted(maps.Keys(c.Aliases)) {
		name := libconfig.EnvName(envPrefix, "gateway_aliases_"+alias)
		if name == "" {
			continue
		}
		c.Env.Aliases[alias] = name
		if v, ok := os.LookupEnv(name); ok {
			c.Aliases[alias] = v
		}
	}
	c.Env.ResponseHeaderTimeout = libconfig.EnvName(envPrefix, "gateway_response_header_timeout")
	c.Env.MaxAttempts = libconfig.EnvName(envPrefix, "gateway_retry_max_attempts")
	c.Env.BaseDelay = libconfig.EnvName(envPrefix, "gateway_retry_base_delay")
	c.Env.MaxDelay = libconfig.EnvName(envPrefix, "gateway_retry_max_delay")
	if err := libconfig.SetDurationFromEnv(&c.ResponseHeaderTimeout, c.Env.ResponseHeaderTimeout); err != nil {
		return err
	}
	if err := libconfig.SetFromEnv(&c.Retry.MaxAttempts, c.Env.MaxAttempts, strconv.Atoi); err != nil {
		return err
	}
	if err := libconfig.SetDurationFromEnv(&c.Retry.BaseDelay, c.Env.BaseDelay); err != nil {
		return err
	}
	if err := libconfig.SetDurationFromEnv(&c.Retry.MaxDelay, c.Env.MaxDelay); err != nil {
		return err
	}
	if envPrefix != "" {
		c.Env.Token = gatewayTokenVariable
		if v, ok := os.LookupEnv(gatewayTokenVariable); ok {
			c.Token = v
		}
	}
	for _, alias := range slices.Sorted(maps.Keys(c.Aliases)) {
		u, err := url.Parse(c.Aliases[alias])
		if err != nil || !u.IsAbs() || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return fmt.Errorf("aliases %q: %q is not an absolute http or https URL", alias, c.Aliases[alias])
		}
	}
	if *c.ResponseHeaderTimeout < 0 {
		return fmt.Errorf("response_header_timeout must not be negative, got %s", c.ResponseHeaderTimeout)
	}
	if *c.Retry.MaxAttempts < 1 {
		return fmt.Errorf("retry max_attempts must be at least 1, got %d", *c.Retry.MaxAttempts)
	}
	if *c.Retry.BaseDelay < 0 {
		return fmt.Errorf("retry base_delay must not be negative, got %s", c.Retry.BaseDelay)
	}
	if *c.Retry.MaxDelay < 0 {
		return fmt.Errorf("retry max_delay must not be negative, got %s", c.Retry.MaxDelay)
	}
	return nil
}
