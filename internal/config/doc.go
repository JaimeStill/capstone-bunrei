// Package config declares the service's layered configuration.
//
//   - [Config] is the root: the library capability blocks (log, server,
//     go-database's connection block, whose name is required, go-storage's
//     connection block, whose container is required, go-messaging's
//     messaging block, whose source is required, and its NATS broker and
//     work-queue blocks, nats and nats_queue, each owning its stream and
//     requiring its stream name and subjects), the service-owned object
//     layout, read policy, upload policy, submission policy, sweep policy,
//     model gateway, replica bounds, processing profiles, docproc's run
//     settings, and jobs policy, and the shutdown timeout.
//     The timeout comes from go-core's lifecycle.Config, embedded by value
//     and untagged, so shutdown_timeout is a top-level key, and Config.Config
//     is the block the composition root hands the lifecycle Coordinator. Its
//     Merge and Finalize delegate to each block's own, and its Finalize
//     checks the sweep's object ages against the objects block's renew age
//     and each profile's endpoints against the gateway's aliases.
//   - [ObjectsConfig] is the service-owned object layout, with its own Merge
//     and Finalize: the content, input, and upload prefixes in the storage
//     container and the content and input stores' shared renew age.
//     [ObjectsEnv] records the environment-variable names its Finalize read.
//   - [ReadsConfig] is the service-owned read policy, with its own Merge and
//     Finalize; its Limits method hands the policy to a handler as
//     web.Limits. [ReadsEnv] records the environment-variable names its
//     Finalize read.
//   - [UploadsConfig] is the service-owned upload policy, with its own
//     Merge and Finalize: the lifetime of a resumable upload and the chunk
//     size, the most content one creation or append carries, and through
//     its ObjectAge method the age the sweeper reclaims the upload prefix's
//     objects at, twice the lifetime. [UploadsEnv] records the
//     environment-variable names its Finalize read.
//   - [SubmissionsConfig] is the service-owned submission policy, with its
//     own Merge and Finalize: the small-document limit, the most bytes a
//     submitted document decodes to, and the retention of a Submit's
//     idempotency record. [SubmissionsEnv] records the environment-variable
//     names its Finalize read.
//   - [SweepConfig] is the service-owned sweep policy, with its own Merge
//     and Finalize: the sweeper's interval and pass budget, and the age of
//     each reclaimer, the outbox, the inbox, docproc's index, and the
//     content and input prefixes. [SweepEnv] records the
//     environment-variable names its Finalize read.
//   - [GatewayConfig] is how the service reaches the model gateway, with
//     its own Merge and Finalize: each alias's base URL, the transport's
//     response header timeout, the retry policy as [GatewayRetry], and the
//     consumer key, read from AI_GATEWAY_TOKEN. [GatewayEnv] records the
//     environment-variable names its Finalize read.
//   - [BoundsConfig] is the replica's bounds, the model requests of each
//     capability in flight at once, with its own Merge and Finalize.
//     [BoundsEnv] records the environment-variable names its Finalize read.
//   - [ProfilesConfig] is the processing profiles, each a [ProfileConfig]:
//     a name and version, which make its versioned name, its clients'
//     transcription mode and input types, and its settings, which its
//     Finalize decodes and validates with docinfer's profile package. Root
//     Finalize checks that each endpoint a profile names is a gateway alias.
//   - [DocprocConfig] is docproc's run settings, one flat object of
//     docproc's settings package's keys and Bunrei's soffice_memory, merged
//     key by key across the layers and overridden key by key from
//     <PREFIX>_DOCPROC_<KEY>; its Finalize decodes them with settings.Decode,
//     soffice_memory apart, naming each refused value's key or variable, and
//     assembles them into a settings.Run whose stage options carry
//     soffice_memory as LibreOfficeMemory.
//   - [JobsConfig] is the jobs policy, with its own Merge and Finalize: the
//     replica's workers, the checkpoint interval, the required work_dir, the
//     excluded docproc routes, docproc's PostgreSQL index's lease and flush,
//     and the work and dead-letter worker groups, each a [WorkerConfig].
//     [JobsEnv] and [WorkerEnv] record the environment-variable names its
//     Finalize read.
//   - [Load] reads the layered files, decoding each strictly, and finalizes
//     the result under the service's env prefix.
//
// The unexported envPrefix const is the single place a seeded service
// renames its environment namespace.
package config
