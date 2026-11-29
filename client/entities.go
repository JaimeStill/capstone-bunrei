package client

import (
	"time"

	"github.com/standards-lab/docinfer"
	"github.com/standards-lab/docinfer/job"
)

// Version is the version of the client module's wire, grown by addition only: the shapes of
// [Job], [Manifest], [Attempt], and the job's event data. Bunrei's events carry it in their
// dataschema, urn:standards-lab:bunrei:client: followed by Version.
const Version = "1"

// State is where a job stands.
type State string

// The states: a job is queued until an attempt starts it, running while the attempt runs, and
// ends completed, failed, or cancelled.
const (
	StateQueued    State = "queued"
	StateRunning   State = "running"
	StateCompleted State = "completed"
	StateFailed    State = "failed"
	StateCancelled State = "cancelled"
)

// Job is one input's processing, the unit of retry, as the fold of its events reads it.
type Job struct {
	ID      string `json:"id"`      // a UUIDv7, which Bunrei mints
	Profile string `json:"profile"` // the versioned processing profile
	Name    string `json:"name"`    // the document's file name
	Size    int64  `json:"size"`    // the input's size in bytes
	SHA256  string `json:"sha256"`  // the input content's SHA-256, lowercase hex
	State   State  `json:"state"`
	// Attempt is the work queue's delivery, from 1; 0 before the first attempt starts.
	Attempt  int       `json:"attempt"`
	Sequence uint64    `json:"sequence"`           // the jobsequence of the job's last event
	Manifest *Manifest `json:"manifest,omitempty"` // set once the job completes
	Error    string    `json:"error,omitempty"`    // the error the job failed with
}

// Manifest is what a completed job's results add up to over every jobsequence from 1 through
// its completed event's, every attempt's batches included.
type Manifest struct {
	Batches int `json:"batches"` // the batch events
	Chunks  int `json:"chunks"`  // their batchchunks, summed
	// Digest is the lowercase hex SHA-256 over those batches' batchdigest values in sequence
	// order, each prefixed by its length as an 8-byte big-endian integer.
	Digest   string    `json:"digest"`
	Attempts []Attempt `json:"attempts"` // one per started event, in order
}

// Attempt is one attempt's entry in a [Manifest].
type Attempt struct {
	Done *job.Done `json:"done,omitempty"` // the attempt's job.Done; nil when it ended without one
}

// Queued is the data of bunrei.job.queued: the job's input, and the caller's three extracts,
// each docinfer's Options field of the same name and nil when the caller asked none.
type Queued struct {
	Profile   string            `json:"profile"`
	Name      string            `json:"name"`
	MediaType string            `json:"media_type"`
	Size      int64             `json:"size"`
	SHA256    string            `json:"sha256"`
	Extract   *docinfer.Extract `json:"extract,omitempty"`  // runs on each source text
	Document  *docinfer.Extract `json:"document,omitempty"` // runs over the job's whole text
	Timeline  *docinfer.Extract `json:"timeline,omitempty"` // runs over each video's timeline
}

// Started is the data of bunrei.job.started: the attempt, the replica running it, and the
// docinfer Profile its profile resolved to when it started, prompt overrides applied.
type Started struct {
	Attempt int              `json:"attempt"`
	Replica string           `json:"replica"`
	Profile docinfer.Profile `json:"profile"`
}

// AttemptFailed is the data of bunrei.job.attempt.failed: an attempt that failed with
// deliveries left, and its error.
type AttemptFailed struct {
	Attempt int    `json:"attempt"`
	Error   string `json:"error"`
}

// Failed is the data of bunrei.job.failed: the attempt the job failed on, and its error.
type Failed struct {
	Attempt int    `json:"attempt"`
	Error   string `json:"error"`
}

// Profile is one processing profile Bunrei serves, as ListProfiles returns it: its versioned
// name, which a Command's profile names, and the docinfer Profile it resolves to with the prompt
// overrides active when it was listed.
type Profile struct {
	Name     string           `json:"name"`
	Resolved docinfer.Profile `json:"resolved"`
}

// Stage is a stage of a profile's pipeline whose prompt an override replaces the instructions of.
type Stage string

// The stages: vision, the prompt sent with each image, and transcription, the prompt sent with
// each audio segment.
const (
	StageVision        Stage = "vision"
	StageTranscription Stage = "transcription"
)

// PromptOverride is a prompt override as GetPromptOverride returns it: instructions stored at
// runtime that replace a profile's default instructions for one stage while the override is
// active. At most one override of a profile and stage is active. An override changes until an
// attempt start first resolves it, which sets Used.
type PromptOverride struct {
	ID           string     `json:"id"`           // a UUIDv7, which Bunrei mints
	Profile      string     `json:"profile"`      // the versioned processing profile
	Stage        Stage      `json:"stage"`        // the stage whose instructions it replaces
	Name         string     `json:"name"`         // unique within its profile and stage
	Instructions string     `json:"instructions"` // the instructions it sends in the default's place
	Active       bool       `json:"active"`       // whether its profile and stage send it
	Created      time.Time  `json:"created"`      // when it was created
	Updated      time.Time  `json:"updated"`      // when it last changed
	Used         *time.Time `json:"used"`         // when an attempt start first resolved it; null until then
}

// CurrentPrompt is a profile's prompt for one stage as GetCurrentPrompt returns it: what an
// attempt starting now sends, the effective instructions followed by the specification.
type CurrentPrompt struct {
	Profile       string          `json:"profile"`       // the versioned processing profile
	Stage         Stage           `json:"stage"`         // the stage whose prompt it is
	Override      *PromptOverride `json:"override"`      // the active override; null when the default applies
	Instructions  string          `json:"instructions"`  // the override's instructions, else the profile's default
	Specification string          `json:"specification"` // the profile's configured specification for the stage
}
