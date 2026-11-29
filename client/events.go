package client

// The job's 13 event types, each bunrei.job. followed by its name. The data each carries, and the
// layer that produces it, are the events note's: [Queued], [Started], [Manifest],
// [AttemptFailed], and [Failed]; docproc's dispatch.Event for a part, an output, and a warning;
// docinfer's Inference and Batch; and docinfer job's Checkpoint. TypeCancelRequested and
// TypeCancelled carry no data.
const (
	TypeQueued          = "bunrei.job.queued"
	TypeStarted         = "bunrei.job.started"
	TypePart            = "bunrei.job.part"
	TypeOutput          = "bunrei.job.output"
	TypeWarning         = "bunrei.job.warning"
	TypeInference       = "bunrei.job.inference"
	TypeBatch           = "bunrei.job.batch"
	TypeCheckpoint      = "bunrei.job.checkpoint"
	TypeCancelRequested = "bunrei.job.cancel_requested"
	TypeCompleted       = "bunrei.job.completed"
	TypeAttemptFailed   = "bunrei.job.attempt.failed"
	TypeFailed          = "bunrei.job.failed"
	TypeCancelled       = "bunrei.job.cancelled"
)

// The extension attributes of a job's events: the job's ID as ExtCorrelation, the event that
// caused it as ExtCausation, the layer that produced it as ExtLayer, its place in the job as
// ExtSequence, and on a batch its digest and chunk count as ExtBatchDigest and ExtBatchChunks.
const (
	ExtCorrelation = "correlationid"
	ExtCausation   = "causationid"
	ExtLayer       = "layer"
	ExtSequence    = "jobsequence"
	ExtBatchDigest = "batchdigest"
	ExtBatchChunks = "batchchunks"
)

// The layers that produce a job's events, the values of [ExtLayer]: Bunrei itself, docproc, and
// docinfer.
const (
	LayerBunrei   = "bunrei"
	LayerDocproc  = "docproc"
	LayerDocinfer = "docinfer"
)

// Source is the source of every event Bunrei appends: the service, never a replica.
const Source = "bunrei"
