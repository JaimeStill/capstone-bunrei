// Package apptest holds the composition root's test fixtures, built over
// the graph and the nodes [app.App] publishes: each replaces a node's
// constructor with a substitute, defines a fixture node on the graph, or
// observes which nodes a build reaches.
//
// The package exports:
//
//   - [FakeStorage], which replaces the object store's client with a
//     storagetest fake
//   - [RunSet] and [BuildAsRun]: the nodes Run builds, and their Build
//   - [ObserveRun], the nodes a Run under a cancelled context builds
//   - [FixtureReactor], a reactor node defined above the router
package apptest
