# The job's events

A job's subject, `bunrei.job.<job>`, holds the job's events in order, and each event names the
event that caused it as its `causationid`. `queued` starts the job. Each attempt appends
`started`, then one event for each part, output, warning, inference, batch, and checkpoint its run
yields:

- a `part` is caused by its parent part's event, or, for the input, which has no parent, by
  `started`;
- an `output`, a `warning`, or an `inference` is caused by its part's event;
- a `batch` is caused by `started`, and carries its digest as `batchdigest` and its chunk count as
  `batchchunks`;
- a `checkpoint` is caused by `started`.

The attempt ends with `completed` or `attempt.failed`. `completed`'s manifest is the
`client.Tally` of every attempt's batches. A cancellation appends `cancel_requested` and
`cancelled`, and a job the work queue dead-letters ends with `failed`.

Each attempt mints its own part event IDs, so a `causationid` can name a part event that was never
appended. A part's lineage is therefore docproc's `Part.ID` and `Part.Parent`. A resumed attempt
re-emits the content it replays from cache or a checkpoint under its own IDs, so a consumer
de-duplicates on the event's source and docproc's part ID.

Each batch fits in one event under the `batch_bytes` bound that
[Service configuration](configuration.md#profiles) describes. The package documentation of
[`domain/jobs`](../domain/jobs/doc.go) and [`client`](../client/doc.go) describes the stream and
its names.
