// Package profiles is the ListProfiles Query: each processing profile Bunrei serves, by its
// versioned name, with the docinfer Profile its pipeline resolved to, served as GET
// /api/profiles; and the lookup of one profile, which the Commands that queue a job check the
// profile they name against.
//
// The profiles are the composition root's pipelines, read through [Pipelines], whose pipelines
// are built when the service starts, before it takes a request.
//
// The package's API:
//
//   - [Pipelines]: the lookup of the pipelines the service is built over.
//   - [Service], built by [New]: [Service.List] and [Service.Profile].
//   - [Routes]: the route group the composition root mounts.
package profiles
