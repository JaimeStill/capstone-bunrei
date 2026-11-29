# The job's events

A job's events are kept in order on its `bunrei.job.<job>` subject, each naming the event that
caused it as its `causationid`. `queued` starts the job, and each attempt appends `started`, then
the event of each update its run yields:

- a `part`, caused by its parent part's own event, or, for the input, which has no parent, by
  `started`;
- an `output`, a `warning`, or an `inference`, caused by its part's event;
- a `batch`, carrying its digest as `batchdigest` and its chunk count as `batchchunks`, and a
  `checkpoint`, each caused by `started`.

The attempt ends with `completed`, whose manifest is the `client.Tally` of every attempt's
batches, or with `attempt.failed`. A cancellation appends `cancel_requested` and `cancelled`, and
a job the work queue dead-letters ends with `failed`.

A part's event ID is minted per attempt, so a `causationid` can name a part event that was never
appended, and a part's lineage is docproc's `Part.ID` and `Part.Parent`. A resumed attempt
re-emits the content it replays from cache or a checkpoint under its own IDs, so a consumer
de-duplicates on the event's source and docproc's part ID.

Each batch fits one event under the `batch_bytes` bound that
[Service configuration](configuration.md#profiles) describes. The
[`domain/jobs`](../domain/jobs/doc.go) and [`client`](../client/doc.go) package documentation
describe the stream and its names.
