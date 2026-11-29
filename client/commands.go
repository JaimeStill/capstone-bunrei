package client

import "github.com/standards-lab/docinfer"

// Submit is the Submit Command: a whole document, at most the small-document limit, queued as
// one job under the caller's idempotency ID. Its JSON carries Content as base64. A Submit
// repeating an ID with the same profile, name, media type, content, and extracts returns the
// first job; the same ID with any of them different is refused with [ProblemSubmitConflict].
type Submit struct {
	ID        string            `json:"id"`         // the caller's idempotency ID
	Profile   string            `json:"profile"`    // a versioned processing profile
	Name      string            `json:"name"`       // the document's file name
	MediaType string            `json:"media_type"` // the document's media type
	Content   []byte            `json:"content"`    // the document's bytes
	Extract   *docinfer.Extract `json:"extract,omitempty"`
	Document  *docinfer.Extract `json:"document,omitempty"`
	Timeline  *docinfer.Extract `json:"timeline,omitempty"`
}

// CompleteUpload is the CompleteUpload Command: a completed upload queued as one job, with a
// profile and the same three optional extracts as [Submit]. A CompleteUpload repeating an upload
// with the same profile and extracts returns the first job; with any of them different it is
// refused with [ProblemSubmitConflict].
type CompleteUpload struct {
	Upload   string            `json:"upload"`  // the completed upload's ID
	Profile  string            `json:"profile"` // a versioned processing profile
	Extract  *docinfer.Extract `json:"extract,omitempty"`
	Document *docinfer.Extract `json:"document,omitempty"`
	Timeline *docinfer.Extract `json:"timeline,omitempty"`
}

// Upload is the final response of the request that completes an upload: the completed upload's
// ID, which [CompleteUpload] names.
type Upload struct {
	ID string `json:"id"`
}

// CreatePromptOverride is the CreatePromptOverride Command: an override of the profile's
// instructions for the stage, stored inactive under its name.
type CreatePromptOverride struct {
	Profile      string `json:"profile"`      // a versioned processing profile Bunrei serves
	Stage        Stage  `json:"stage"`        // a stage the profile runs
	Name         string `json:"name"`         // at most 255 bytes, unique within the profile and stage
	Instructions string `json:"instructions"` // the instructions, not empty
}

// UpdatePromptOverride is the UpdatePromptOverride Command: an unused override's profile, stage,
// name, and instructions, each replacing the override's own. An active override given another
// profile or stage arrives inactive, and its old profile and stage send their default again.
type UpdatePromptOverride struct {
	ID           string `json:"id"`           // the override's ID
	Profile      string `json:"profile"`      // a versioned processing profile Bunrei serves
	Stage        Stage  `json:"stage"`        // a stage the profile runs
	Name         string `json:"name"`         // at most 255 bytes, unique within the profile and stage
	Instructions string `json:"instructions"` // the instructions, not empty
}

// ListPromptOverrides is the ListPromptOverrides Query: which page of the overrides, newest
// first, and the filters they must all match. A zero member doesn't filter or takes the
// server's default.
type ListPromptOverrides struct {
	Profile string // only the overrides of this versioned profile name
	Stage   Stage  // only the overrides of this stage
	Active  *bool  // only the active overrides, or only the inactive ones
	Used    *bool  // only the used overrides, or only the unused ones
	Page    int    // the 1-based page number; 0 reads the first page, or the Cursor's
	Size    int    // the overrides per page; 0 takes the server's default size
	Cursor  string // a previous page's Next, read in place of Page
}
