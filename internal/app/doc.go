// Package app is the composition root. It describes the service as one
// go-core dependency graph, and each architecture layer has one file, which
// defines the layer's nodes in its define function and owns its mount, so
// the layer files are the architecture's layer list:
//
//   - infrastructure.go: defineInfrastructure, the lifecycle configuration
//     and the services the application is composed on: the logger, the
//     PostgreSQL pool, the object store, the content and input stores
//     over it, the JetStream job journal and work queue, go-messaging's
//     runtime over the job journal, the opener of docinfer's cache, the
//     pipelines of the processing profiles, docproc's stage builder, the
//     opener of docproc's index, and the job runners;
//   - admin.go: defineAdmin, the administrative services, and their /admin
//     mount;
//   - domain.go: defineDomain, the domain services, and their /api mount;
//   - reactors.go: defineReactors, the process-lifetime entry points an
//     occurrence drives, each a node whose value is a go-core
//     reactor.Reactor;
//   - server.go: defineServer, the request edge: the readiness the probes
//     report, the router, and the server;
//   - routes.go: the list of mounts;
//   - middleware.go: the router-level middleware stack, outermost first.
//
// [Nodes] holds one handle per node, the single description of what the
// service is composed of: each define function fills its own part of one
// Nodes value, declaring each node's order and group membership on its
// Define line, and its constructors, methods on *Nodes, read the lower
// layers' nodes from it with Use; [Nodes] states how each field names its
// node. [App] is the described process. [New] is the cold start: it
// describes the graph, layer by layer, lowest first, constructs nothing,
// and cannot fail. [App.Graph] and [App.Nodes] publish the graph and its
// handles, so a caller can Observe or Replace a node before Run. [App.Run]
// is the hot start plus shutdown: it runs a go-web-sdk web.Service, which
// builds [App.Roots], the server, the reactors group, and the schema, plus
// the lifecycle config node, hands the System to go-core's lifecycle
// Coordinator, and returns the process exit code. A constructor's error
// fails the Build, and Run writes "service failed: " and the error, which
// names the failing node, to the stderr it is given; a wiring mistake
// panics during Build.
//
// What a node takes part in is inferred from its value's methods: a
// lifecycle.Starter or Stopper is started or stopped, a Subsystem is both, a
// ReadyStarter (a Starter that also implements Ready) joins the readiness
// probe, and a Monitored has its runtime error watched. A value with Ready
// but no Start joins no readiness check. Nodes start in layer order and
// drain in reverse. The server orders itself after the reactors group, so
// it is alone in the top layer: it starts after every other node and drains
// first, so in-flight requests complete before what they run on closes. The
// service's logger reaches the server, the middleware, and every mount's
// error writer. The probes register on the router's native mux, outside
// every module's middleware, query live on every request through the
// readiness node's value, and report the Coordinator's status under the
// "lifecycle" name, ahead of the nodes' own checks in layer, then
// definition, order.
//
// Routes and reactors are the two ways the running process is entered: a
// caller drives a route, and an occurrence the process receives or
// discovers drives a reactor. A route reads the domain nodes, and a
// reactor may; neither is a domain service itself. Extending the service
// means defining a node in its layer's define function, and joining a
// reactor to the Nodes.Reactors group with graph.In on its Define line;
// the signatures, cmd/server, and [App.Run] stay untouched.
//
// # The layers
//
// The infrastructure layer holds the lifecycle config the Coordinator is
// configured from and the services the application is composed on, read
// from the config node: the logger, written to the writer node, and the
// database, go-database's PostgreSQL pool over the database block, and the
// sql, the sqlate session over that pool with the PostgreSQL dialect, which
// the schema, the domain stores, and the sweeper share; the storage,
// go-storage's Store over its s3 provider and the storage block, whose
// Start ensures the bucket, which the stack never creates, and whose Ready
// joins the readiness probe; and, over the storage, the content and the
// input, each a docproc/storage Content under its prefix from the objects
// block with the block's renew age: docproc's content store, and the store
// of each job's staged input by its declared SHA-256. The content and the
// input own nothing and never run, so neither is a lifecycle participant;
// the submissions node Uses the input, and the outputs node the content, so
// both are built, and a wiring mistake in either fails at startup. The job
// journal is go-messaging's NATS broker over the nats block, the owner of
// the BUNREI_JOBS stream, which captures the block's prefix, bunrei.job.>
// by default, and holds each job's events on its subject, the prefix, a
// dot, and the job's ID; the work queue is go-messaging's NATS work queue
// over the nats_queue block, the owner of the BUNREI_WORK work-queue
// stream, which holds the jobs on bunrei.work and their dead letters on
// bunrei.work.dead. Each provisions its stream on file storage at Start,
// with the block's max age, and joins the readiness probe. The submissions
// node enqueues on the work queue, and the work workers and the dead-letter
// worker take from it. The runtime is go-messaging's Runtime, built by
// messaging.Setup from the messaging block, over the job journal as its
// broker, go-messaging/postgres's outbox and inbox statements, the
// shutdown timeout as its drain, and the logger; the workers run through
// its Work. It owns nothing and never runs, so it is no lifecycle
// participant.
//
// The pipelines node is the root-level pipelines package's Set: each
// processing profile's docinfer pipeline, looked up by its versioned name.
// It builds one go-ai client per capability of each profile, plus the
// tokenizer, against the gateway block's alias for that capability's
// endpoint, in Chat Completions. Each client carries the block's retry
// policy, the token as its bearer token, and a transport whose response
// header timeout is the block's. A profile's transcription client carries
// its transcription mode; its embeddings and tokenizer clients carry its
// input types. Every pipeline shares one docinfer.Bounds, from the bounds
// block, and the inference cache node's docinfer cache over the sql. Start
// opens the cache, resolves every profile's served models, and builds each
// pipeline, so a profile that can't resolve fails the startup, naming the
// profile and the capability; it keeps the served models it resolved, so a
// pipeline over other prompts is built without listing them again. The
// node joins no readiness check. The profiles node Uses it, so it sits in
// a layer below the server, and no request is taken before every pipeline
// is built.
//
// The runners node is the root-level runners package's Set: each
// processing profile's docinfer job.Runner, looked up by its versioned
// name, over one docproc dispatcher. Its constructor refuses a jobs block
// work_dir that doesn't exist, naming it, so the Build fails before
// anything starts. It Uses the pipelines, the content, the stage builder,
// which builds docproc's stages with stages.Build over the host's tools
// found by exec.LookPath, and the docproc index, the opener of
// docproc/postgres's Index on the sql with the jobs block's index_lease and
// index_flush. Its Start, after the pipelines', empties work_dir's
// contents, never the directory; builds the stages from the docproc block's
// assembled run settings with the jobs block's excluded routes, an empty
// tool Env, and soffice run through the exec runner under the block's
// soffice_memory; logs the stage table, a "docproc tool" record per tool
// and a "docproc stage" record per route; refuses to start while a route
// the jobs block doesn't exclude is missing, naming each with its row's
// reason; opens the index; builds the dispatcher on work_dir under the run
// settings' limits, release bound, and content writes; and builds one
// runner per pipeline with the jobs block's checkpoint_every. Each
// profile's runner is its current one: a resolution whose prompts differ
// from it builds the profile's pipeline over them, from the pipelines'
// resolved models, and a runner on the same dispatcher, which replace it
// for later resolutions, while an attempt keeps the runner it started on.
// Its Shutdown closes the index, and it joins no readiness check. The
// resolver Uses it, and the work workers and the profiles Use the resolver,
// so it is built and started below them.
//
// An auth client joins as the service grows, its own node, with any order
// it needs declared on its Define line. A service whose value implements
// lifecycle.Subsystem takes part in startup and shutdown through its own
// methods, and its constructor opens nothing: connectivity belongs to its
// Start, so a failed Build leaks no connections.
//
// The admin layer is the administrative counterpart of the domain layer:
// one node per admin domain, each administering one infrastructure service
// over the library mechanisms it triggers and reading that service's node
// with Use. One that verifies and corrects the state of the infrastructure
// it administers is a lifecycle participant, and the domains that depend on
// that state Use it. Each admin domain's route group mounts into the /admin
// group, with its service and the logger for its error writer read with
// Use. The schema is go-database's admin.Service over the database: its
// Start applies, bottom-first, docproc's index set, docinfer's cache set,
// go-messaging's outbox and inbox set, and Bunrei's own set from the schema
// package, and its Ready joins the readiness probe beside the database's.
// It is one of [App.Roots] until a domain node Uses it, and the server
// orders itself after it, so the schema is current before the first
// request. It mounts no routes yet, and the /admin group ships empty. In
// production the admin mount belongs on its own listener, authenticated and
// unreachable from the public API's network path, an isolation the
// application settles when the first admin service arrives.
//
// The domain layer has one node per domain layer. Domain services are
// defined in the module's base-layer domain packages, one package per layer
// under domain/, and each node's constructor builds its service from the
// infrastructure nodes it Uses, never from Nodes itself. Domain services
// own no resource and never run, so none is a lifecycle participant. The
// jobs node is the job root, domain/jobs's Service over the job journal,
// handed the nats block's prefix as the prefix of its subjects. It orders
// itself after the work queue and the schema too, so the domain layer
// starts after all of its infrastructure and after the migrations; every
// domain node orders itself after the schema. The submissions node Uses it.
// The resolver node is the runners package's Resolver over the runners and
// the prompts node, the resolution an attempt start and ListProfiles share:
// the prompts a profile sends now, its active overrides' instructions in
// place of the defaults, and the runner whose pipeline sends them, reused
// when they are the current runner's and rebuilt when not; every replica
// resolves on its own, at each attempt start. The profiles node is
// domain/profiles's Service, ListProfiles and the lookup of one profile,
// over the pipelines and the resolver; it mounts /api/profiles, and the
// submissions node Uses it to refuse a profile Bunrei doesn't serve. The
// uploads node is domain/uploads's Service, go-web-sdk's upload.Store over
// the sql and the storage, its chunks under the objects block's upload
// prefix; it mounts /api/uploads, go-web-sdk's upload handler, with the
// server block's Transfer at the uploads block's chunk size and the uploads
// block's lifetime, each completed upload handed to the submissions node's
// Complete, and the sweeper Uses it for its reclaimer. The submissions node
// is domain/submissions's Service, Submit, Complete, and CompleteUpload,
// over the sql, the profiles, the input, the job root, and the work queue,
// handed the submissions block's small-document limit and retention and the
// uploads block's lifetime; it mounts /api/jobs, Submit, and
// /api/uploads/{id}/complete, CompleteUpload, and the sweeper Uses it for
// its two reclaimers. The jobs node mounts /api/jobs/{id}, GetJob, and
// /api/jobs/{id}/cancel, CancelJob. The outputs node is domain/outputs's
// Service, GetOutput, over the content; it mounts /api/outputs/{sha256},
// handed the server block's Transfer for the write deadline of the content
// it streams. The prompts node is domain/prompts's Service, the prompt
// overrides' Commands and Queries, over the sql and the pipelines, whose
// default prompts are the lookup of the profiles an override may name and
// the stages each runs; it mounts /api/prompt-overrides, handed the reads
// block's limits, continued by cursor, for ListPromptOverrides, and
// /api/profiles/{profile}/prompts/{stage}, GetCurrentPrompt. A package that
// does own a resource and run belongs in the infrastructure layer, if it is
// built once at startup, or the reactors layer, if it reacts to an external
// occurrence for the life of the process. Each domain layer's route group
// mounts into the /api group, its handler handed, at the construction site,
// its service, its policy from the config node (cfg.Reads.Limits() for a
// collection read), and the logger for its error writer
// (web.NewErrorWriter(logger, ...)); a route that moves a large body is
// handed the server block's Transfer for its deadlines.
//
// A reactor runs for the process lifetime, driven by an occurrence (a
// subscription, an interval, a wake on demand) rather than a caller, the
// inbound counterpart to a route. It often dispatches each occurrence to a
// domain service call, but need not. Each reactor is its own node, a
// lifecycle participant whose constructor Uses the infrastructure nodes for
// the transport connection it owns and the domain nodes it dispatches to.
// The node's value is a go-core reactor.Reactor, which reactor.New returns
// over a Source, a handler, and a reactor.Options. The Source is
// reactor.Every for a plain interval, or reactor.Wake for an interval that
// a nudge can also trigger. reactor.Options.CancelAfter sets how long a
// drain lets the handling in flight run before it cancels it, and
// reactor.CancelWithin returns half the shutdown timeout for that field;
// under the zero Options, the drain cancels the handling only when its
// context ends. The Coordinator infers from the value's methods that the
// reactor starts with its layer, drains before the nodes it uses, joins
// the readiness probe under its node's name, and ends the run on its
// failure.
//
// The sweeper is one reactor: go-database's sweep.Sweeper, its interval
// and pass budget from the sweep block, over nine reclaimers, each under
// its own advisory lock: index, docproc's index retention at the block's
// index_age; outbox and inbox, go-messaging's retention of the published
// outbox rows and the handled inbox rows at outbox_age and inbox_age;
// content and input, an expiry.Reclaimer over the storage for each of the
// objects block's content and input prefixes, at content_age and
// input_age; uploads, the uploads node's reclaimer of the expired uploads'
// rows; upload objects, an expiry.Reclaimer over the upload prefix at
// twice the uploads block's lifetime; submissions, the submissions node's
// reclaimer of the expired submission records; and completed uploads, its
// reclaimer of the completed upload records past the uploads block's
// lifetime. It Uses the sql, the storage, and the uploads and
// submissions nodes and orders itself after the schema, so its first pass
// finds the migrated tables and a started store.
//
// The work workers are the members of the work queue's worker group,
// "work", taking the jobs enqueued on the queue's subject: the jobs block's
// workers members, each a reactor the runtime's Work builds over the work
// queue, since a member holds one job at a time. Their value, [Members], is
// one lifecycle participant over them, starting, draining, and reporting
// readiness and failure for all of them. Each member runs the jobs node's
// domain/jobs Worker over the resolver and the input, its started events
// carrying the replica's host name, which os.Hostname gives at the Build.
// The group's delivery policy is the jobs block's work_worker, and it
// dead-letters onto the nats_queue block's dead_letter subject. The
// dead-letter worker is the one member of the "work-dead" group, a reactor
// the runtime's Work builds over the work queue, taking that dead-letter
// subject and parking its own dead letters on it plus ".parked", under the
// jobs block's dead_letter_worker policy; it runs domain/jobs's
// DeadLetters, ending each dead-lettered job failed. The work workers Use
// the resolver, which Uses the runners, which Use the pipelines, and the
// dead-letter worker orders itself after the runners; both order themselves
// after the schema. So each starts after the schema, the pipelines, and the
// dispatcher, and drains before them, and no job runs before the stages and
// the runners are built or after they close.
//
// The request edge's readiness is a fresh node, so each Build's starts
// unbound, ready for the Coordinator that Build's System is handed to. The
// probes register with the zero web.Problem, which keeps the SDK's
// readiness defaults: type about:blank, status 503 with its status text as
// the title, the generic detail, and the checks extension member. A service
// passes its own not-ready problem type once it has one.
//
// The middleware stack reads infrastructure nodes only: request logging,
// and cross-cutting concerns like it, need infrastructure primitives, not
// domain services. A middleware that has to reach a domain service is
// domain logic, and belongs in a route or a reactor instead. RequestID
// runs ahead of RequestLogger, so the log record carries the request id.
// Recoverer turns a handler's panic into a logged 500, which RequestLogger
// records with its status; it works on either side of RequestLogger, and
// the template places it inside. A BodyLimit, when a service adds one,
// goes ahead of RequestLogger and Recoverer; the chain order in
// go-web-sdk's middleware package documentation states why.
package app
