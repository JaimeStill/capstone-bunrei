// Package pipelines holds a replica's docinfer pipelines, one per processing profile, looked up
// by the profile's versioned name: the lookup the domain reads a profile's pipeline through.
//
// [New] takes a [Config]: each [Profile], its settings as docinfer's profile package holds them and
// the go-ai clients the composition root built for them, the docinfer.Bounds every pipeline shares,
// and the opener of the docinfer.Cache they share. It builds nothing. [Set.Start], which the
// lifecycle runs at startup, opens the cache, resolves every profile's served models with
// docinfer's profile.Resolve, and builds each pipeline with profile.New; a profile that can't
// resolve or build fails the start, naming the profile and the capability. [Set.Pipeline] looks a
// pipeline up by its profile's versioned name, [Set.Profile] the pipeline's resolved docinfer
// Profile, [Set.Prompts] the profile's default prompts, and [Set.Names] lists the names in
// configuration order. [Set.Build] builds a new pipeline of a profile over other prompts, each
// stage's a [Prompt] of instructions and specification, from the served models Start resolved,
// listing none again; the pipeline of the default prompts has the startup pipeline's Profile. The
// package builds no client and imports nothing of the service's composition root.
package pipelines
