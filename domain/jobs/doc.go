// Package jobs is the job root: a job's state is its events, kept in order on the subject prefix,
// bunrei.job unless [Options] sets another, followed by a dot and the job's ID, and read and
// appended through go-messaging's Journal.
//
// Loading a job folds its events. Every event advances the job's gap-free sequence by one, which
// becomes the job's Sequence and the next event's jobsequence: a count the fold derives, not the
// stream sequence. queued sets the job's input and state queued; started sets state running and
// the attempt, and adds an attempt entry; attempt.failed records its error and returns the job to
// queued; cancel_requested marks cancellation requested; completed, failed, and cancelled end the
// job; checkpoint keeps its After. A batch folds from its batchdigest and batchchunks headers
// alone, never its data, into the manifest's batch count, chunk count, and digest, across every
// attempt. part, output, warning, and inference only advance the sequence.
//
// Appending asks the caller to decide the next event from the folded job, stamps it, and appends
// it guarded by the subject's last stream sequence, deciding again after another writer's append.
// A caller that holds the job's fold from its last append starts the next one from it, and reads
// the subject only after another writer's append, from the held sequence onward.
//
// Over them the job root serves two routes: GetJob, the job its events fold to, and CancelJob,
// which appends cancel_requested and, while the job is still queued, cancelled, caused by it. A
// started event that lands first wins the guarded append, and the job runs on with its
// cancellation requested.
//
// The [Worker] is the work queue's handler: for each delivery of a job it first resolves the
// attempt through the [Resolver] the composition root gives it, unless the job has ended or its
// cancellation is requested: the prompts the job's profile sends now, each active prompt override
// marked used, and the docinfer job runner that sends them with its resolved Profile, taken as one
// value; a replica that doesn't serve the profile fails the attempt as transient. It then decides,
// in one guarded append, to acknowledge a job that has ended, to append cancelled to one whose
// cancellation is requested, or else to append started, carrying the resolved Profile. A started
// attempt runs the staged input through the resolved runner, keeping it to its end whatever later
// attempts resolve, resuming after the job's last checkpoint, appends the event of each update the
// run yields, a part, an output, a warning, an inference, a batch, or a checkpoint, none for a
// Progress, and ends with completed, whose manifest counts every attempt's batches and carries the
// attempt's Done. An attempt that ends otherwise returns its error, permanent when
// docinfer.Permanent recognizes it or the input is missing, and appends attempt.failed first when
// the job has deliveries left.
//
// Each event an attempt appends names its cause as its causationid. A part is caused by its parent
// part's own event, and the input, which has no parent, by the attempt's started; an output, a
// warning, and an inference by their part's event; a batch, a checkpoint, completed, and
// attempt.failed by the started. A part's event ID is minted by its attempt when the attempt first
// meets the part's ID, so a causationid can name a part event the attempt never appended, and a
// consumer follows the parts' lineage through docproc's Part.ID and Part.Parent. No ID carries over
// to another attempt: a resumed attempt re-emits the content it replays from cache or a checkpoint
// under its own IDs, so a consumer de-duplicates on the event's source and docproc's
// part ID. A batch carries its digest as batchdigest and its chunk count as batchchunks, and
// completed's manifest is the [client.Tally] of every attempt's batches.
//
// [DeadLetters] is the dead-letter queue's handler: for each job the work queue dead-lettered it
// appends failed, with the attempt count and last error of the dead letter's headers, caused by
// the job's last started, or with no causationid when the job never started; a job that has
// ended is acknowledged, and nothing is appended.
//
// The package's API:
//
//   - [Service], built by [New] over a Journal with [Options]: [Service.Load],
//     [Service.Append], [Service.AppendFrom], [Service.Get], and [Service.Cancel].
//   - [Routes]: the route group the composition root mounts, each refusal a problem typed by
//     one of client's Problem constants.
//   - [Job]: the folded job, a [client.Job] and the state the fold keeps beside it, its batches
//     counted by a [client.Tally], with [Job.Ended] and [Job.Results].
//   - [Decide], [Fold], and [Appended]: the caller's decision, a job folded through a stream
//     sequence, and the appended event with the Fold it leaves, the job folded with it.
//   - [TypeWork] and [Work]: the event that puts a job on the work queue, and its data.
//   - [Worker], built by [NewWorker] over the job root with a [WorkerConfig]: [Worker.Handle],
//     the work queue's handler, over the [Resolver] and the [Inputs] store the composition root
//     gives it.
//   - [DeadLetters], built by [NewDeadLetters] over the job root: [DeadLetters.Handle], the
//     dead-letter queue's handler.
//   - [ErrNotFound], [ErrInvalidID], [ErrUnknownType], [ErrEnded], [ErrUnserved], and
//     [ErrInputMissing].
package jobs
