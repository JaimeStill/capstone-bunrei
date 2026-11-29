package jobs

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"

	"github.com/standards-lab/docinfer/job"
	"github.com/standards-lab/go-core/event"

	"github.com/JaimeStill/capstone-bunrei/client"
)

// Job is a job as the fold of its events reads it: the [client.Job] GetJob returns, and the state
// the fold keeps that client.Job has no field for.
type Job struct {
	client.Job
	// CancelRequested reports whether a cancel_requested event has been folded.
	CancelRequested bool
	// Checkpoint is the After of the last checkpoint event, 0 before the first.
	Checkpoint uint64
	// Tally counts the batch events, every attempt's.
	Tally client.Tally
	// Attempts holds one entry per started event, in order, each without its Done.
	Attempts []client.Attempt

	cancelRequest string
	queued        client.Queued
	queuedEvent   string
	startedEvent  string
}

// Ended reports whether the job has ended: completed, failed, or cancelled.
func (j Job) Ended() bool {
	switch j.State {
	case client.StateCompleted, client.StateFailed, client.StateCancelled:
		return true
	}
	return false
}

// Results returns the manifest of the batches folded so far, over every attempt, as the events
// note's manifest rule gives it; the caller adds each attempt's Done.
func (j Job) Results() client.Manifest {
	m := j.Tally.Manifest()
	m.Attempts = slices.Clone(j.Attempts)
	return m
}

// Decide decides the next event of a job from the job as folded, or refuses with an error. The
// event needs only its type, its data, and the extensions the caller sets: causationid, and on a
// batch batchdigest and batchchunks. It may carry its own id; the [Service] stamps the rest.
type Decide func(Job) (event.Event, error)

// Fold is a job as its subject's events fold through Sequence, the stream sequence of the last
// event folded. A Fold is a value: a copy folds on from where the original stood, and folding the
// copy leaves the original as it was.
type Fold struct {
	Job      Job
	Sequence uint64
}

// Appended is an appended event as the [Service] stamped it, and the job with it folded through
// its stream sequence: the Fold that [Service.AppendFrom] starts the job's next append from.
type Appended struct {
	Event event.Event
	Fold
}

func (j Job) apply(e event.Event) (Job, error) {
	j.Attempts = slices.Clip(j.Attempts)
	j.Sequence++
	switch e.Type {
	case client.TypeQueued:
		var d client.Queued
		if err := decode(e, &d); err != nil {
			return j, err
		}
		j.Profile, j.Name, j.Size, j.SHA256 = d.Profile, d.Name, d.Size, d.SHA256
		j.State, j.queued, j.queuedEvent = client.StateQueued, d, e.ID
	case client.TypeStarted:
		var d client.Started
		if err := decode(e, &d); err != nil {
			return j, err
		}
		j.State, j.Attempt, j.startedEvent = client.StateRunning, d.Attempt, e.ID
		j.Attempts = append(j.Attempts, client.Attempt{})
	case client.TypeAttemptFailed:
		var d client.AttemptFailed
		if err := decode(e, &d); err != nil {
			return j, err
		}
		j.State, j.Error = client.StateQueued, d.Error
	case client.TypeCancelRequested:
		if !j.CancelRequested {
			j.CancelRequested, j.cancelRequest = true, e.ID
		}
	case client.TypeCompleted:
		var d client.Manifest
		if err := decode(e, &d); err != nil {
			return j, err
		}
		j.State, j.Manifest = client.StateCompleted, &d
	case client.TypeFailed:
		var d client.Failed
		if err := decode(e, &d); err != nil {
			return j, err
		}
		j.State, j.Error = client.StateFailed, d.Error
	case client.TypeCancelled:
		j.State = client.StateCancelled
	case client.TypeCheckpoint:
		var d job.Checkpoint
		if err := decode(e, &d); err != nil {
			return j, err
		}
		j.Checkpoint = d.After
	case client.TypeBatch:
		return j.batch(e)
	case client.TypePart, client.TypeOutput, client.TypeWarning, client.TypeInference:
	default:
		return j, fmt.Errorf("%w: %q", ErrUnknownType, e.Type)
	}
	return j, nil
}

func (j Job) batch(e event.Event) (Job, error) {
	digest, ok := e.Extensions[client.ExtBatchDigest]
	if !ok {
		return j, fmt.Errorf("%s at jobsequence %d: no %s", e.Type, j.Sequence, client.ExtBatchDigest)
	}
	chunks, err := strconv.Atoi(e.Extensions[client.ExtBatchChunks])
	if err != nil || chunks < 0 {
		return j, fmt.Errorf("%s at jobsequence %d: %s %q is not a count", e.Type, j.Sequence, client.ExtBatchChunks, e.Extensions[client.ExtBatchChunks])
	}
	j.Tally.Add(digest, chunks)
	return j, nil
}

func decode(e event.Event, v any) error {
	if err := json.Unmarshal(e.Data, v); err != nil {
		return fmt.Errorf("%s: data: %w", e.Type, err)
	}
	return nil
}
