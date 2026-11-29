// Package prompts is the prompt overrides' Commands and Queries: instructions stored at runtime
// that replace a profile's default instructions for one stage, vision or transcription, while
// the override is active. CreatePromptOverride, UpdatePromptOverride, DeletePromptOverride,
// ActivatePromptOverride, DeactivatePromptOverride, GetPromptOverride, and ListPromptOverrides
// are served under /api/prompt-overrides, and GetCurrentPrompt, the prompt a profile sends for a
// stage now, under /api/profiles/{profile}/prompts/{stage}.
//
// An override keys on a versioned profile name and a stage, and its name is unique within them.
// It is stored in a PostgreSQL row of the prompt_override table, inactive on creation;
// activation is a separate Command, and at most one override of a profile and stage is active,
// which a partial unique index over the active rows holds. Activating an override deactivates
// the one active before it in the same transaction. An override changes, by Update or Delete,
// until an attempt start first resolves it and marks it used; from then on Update and Delete
// are refused, the override's row locked from the check through the change.
//
// [Service.Resolve] is that resolution: the prompts a profile sends now, each stage's active
// override's instructions in place of its default instructions beside the stage's configured
// specification, read with each active override's row locked and marked used in one transaction,
// keeping the time it was first used. [Service.Active] reads the same prompts and marks nothing.
// The composition root hands them to the resolution an attempt start and ListProfiles share.
//
// Each Command that names a profile and stage checks them against the [Defaults] lookup the
// composition root gives [New], the default prompts of the profiles Bunrei serves, and refuses a
// profile it doesn't serve or a stage that profile doesn't run.
//
// The package's API:
//
//   - [Defaults]: the lookup of the profiles an override may name and the stages each runs.
//   - [Service], built by [New]: [Service.Create], [Service.Update], [Service.Delete],
//     [Service.Activate], [Service.Deactivate], [Service.Get], [Service.List],
//     [Service.Current], [Service.Resolve], and [Service.Active].
//   - [Routes] and [ProfileRoutes]: the route groups the composition root mounts, each refusal a
//     problem typed by one of client's Problem constants.
//   - [BodyLimit]: the most bytes a Command's body may hold.
//   - [ErrInvalid], [ErrTooLarge], [ErrUnknownProfile], [ErrNotFound], [ErrNameTaken], and
//     [ErrUsed].
package prompts
