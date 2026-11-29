package prompts

import "errors"

var (
	// ErrInvalid reports a prompt override ID that is not a UUID; an override missing its profile,
	// name, or instructions, with a name past 255 bytes, or with a stage other than vision and
	// transcription; a list with a malformed parameter, a filter it doesn't take, or a cursor it
	// didn't issue; or a current prompt's stage other than vision and transcription: a 400.
	ErrInvalid = errors.New("invalid prompt override request")

	// ErrTooLarge reports a CreatePromptOverride's or an UpdatePromptOverride's body past
	// [BodyLimit]: a 413.
	ErrTooLarge = errors.New("the body exceeds the prompt override body limit")

	// ErrUnknownProfile reports an override or a current prompt whose profile Bunrei doesn't
	// serve, or whose stage that profile doesn't run: a 422.
	ErrUnknownProfile = errors.New("the profile is not served, or doesn't run the stage")

	// ErrNotFound reports an override ID no override holds: a 404.
	ErrNotFound = errors.New("no prompt override has the ID")

	// ErrNameTaken reports a name another override of the same profile and stage holds: a 409.
	ErrNameTaken = errors.New("another override of the profile and stage has the name")

	// ErrUsed reports an Update or Delete of an override an attempt start has resolved, which no
	// longer changes: a 409.
	ErrUsed = errors.New("the prompt override is used and no longer changes")
)
