// Package integration is the service's integration tier: the harness that
// runs the composed service as the binary and drives it through its
// production seams, and, under the integration build tag, the suite that
// asserts the service's behavior through its API. The harness is built on
// the SDKs' test toolkits, go-core's processtest and go-web-sdk's webtest;
// nothing in the runtime exists for the tests' sake.
//
//   - [Main] is the suite's TestMain: it builds cmd/server once per run.
//   - [Options] holds the stand-in gateway and the BUNREI_* overrides one
//     service process adds.
//     The harness points every process at the compose database through
//     BUNREI_DATABASE_HOST, BUNREI_DATABASE_PORT, and
//     BUNREI_DATABASE_PASSWORD, at the compose S3 gateway through
//     BUNREI_STORAGE_ENDPOINT, BUNREI_STORAGE_ACCOUNT, and
//     BUNREI_STORAGE_KEY, and at the compose NATS server through
//     BUNREI_NATS_URL and BUNREI_NATS_QUEUE_URL, taking each from its own
//     environment when set, as mise run integration sets them, and
//     otherwise from the compose stack's defaults. It aims each of the
//     gateway's [Aliases] at the stand-in gateway through
//     BUNREI_GATEWAY_ALIASES_<ALIAS>, and gives the process [Token] as
//     AI_GATEWAY_TOKEN.
//   - [ModelGateway] stands in for the model gateway, answering each alias's
//     model listing, such as [Listing], the gateway's own.
//   - [NATSURL] is that NATS server, so a test can inspect the streams the
//     service provisions.
//   - [Database] opens the harness's own pool on that database, to read
//     beneath the API.
//   - [Compose] loads the configuration as the binary does, under the
//     same variables, its gateway a ModelGateway answering the Listing, and
//     returns the App over it, unbuilt, so a test can build and drive a
//     node no route reaches.
//   - [Start] runs the service on a reserved port and returns once it is
//     live; [Launch] returns without waiting, and [Service.Ready] waits.
//     Each process runs the service's workers on the work queue, so Launch
//     and [Compose] purge the work queue stream at the test's cleanup, and
//     no job one test leaves runs in a later test's process.
//   - [Run] runs the service once to its exit and returns its stdout,
//     stderr, and exit code apart, for a case whose service exits on its
//     own.
//   - [Service] is one running process: [Service.Addr], [Service.URL], and
//     [Service.Client] reach it, and the embedded processtest.Process
//     stops it and reads its output and exit code.
//   - [RunImage] runs Bunrei's service image, BUNREI_IMAGE or
//     capstone-bunrei:local, as a container on the host's network, pointed
//     at the same stack and stand-in gateway, with a fresh volume at its
//     work_dir and no route excluded, and returns once it is live.
//     [Container] reaches it through [Container.URL] and
//     [Container.Client] and reads its log through [Container.Log]; every
//     container and volume it creates carries [ImageLabel]. [Poll] bounds
//     a wait at a multiple of the processtest failsafe, for a container's
//     start or a job of the image's real tools.
//
// The harness is untagged, so the unit tier type-checks it on every pull
// request; the suite files carry the integration tag. The image tier's file
// carries the image tag: it runs every docproc route through the service
// image's own tools, one input per route, as mise run image runs it, and
// shares the suite's stand-in gateway and journal reads, whose file carries
// both tags. The live tier's one test carries the live tag: it builds the
// service's pipelines node over the base configuration, with an in-memory
// cache, and embeds one text through the starting profile against the real
// model gateway, skipping when AI_GATEWAY_TOKEN is unset.
package integration
