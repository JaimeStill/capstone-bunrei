// Package profiles is the ListProfiles Query: each processing profile Bunrei serves, by its
// versioned name, with the docinfer Profile of the pipeline that sends the prompts active when it
// is called, served as GET /api/profiles; and the lookup of one profile, which the Commands that
// queue a job check the profile they name against.
//
// The profiles are the composition root's pipelines, read through [Pipelines], whose pipelines
// are built when the service starts, before it takes a request. ListProfiles resolves each
// profile through the [Resolver] the composition root gives it, the resolution an attempt start
// makes, so it shows the prompt overrides active now, and marks none used.
//
// The package's API:
//
//   - [Pipelines] and [Resolver]: the lookup of the pipelines the service is built over, and the
//     resolution of the prompts each sends now.
//   - [Service], built by [New]: [Service.List] and [Service.Profile].
//   - [Routes]: the route group the composition root mounts.
package profiles
