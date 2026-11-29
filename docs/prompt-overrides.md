# Prompt overrides

A prompt override replaces a profile's default instructions for one stage, vision or
transcription, at runtime; the stage's configured specification still follows them
([Service configuration](configuration.md#profiles)). The
[`domain/prompts`](../domain/prompts/doc.go) package serves the overrides under `/api`, and the
client's [package documentation](../client/doc.go) lists each method:

| Route | Command or Query |
|-------|------------------|
| `POST /prompt-overrides` | CreatePromptOverride, stored inactive |
| `PUT /prompt-overrides/{id}` | UpdatePromptOverride |
| `DELETE /prompt-overrides/{id}` | DeletePromptOverride |
| `POST /prompt-overrides/{id}/activate` | ActivatePromptOverride |
| `POST /prompt-overrides/{id}/deactivate` | DeactivatePromptOverride |
| `GET /prompt-overrides/{id}` | GetPromptOverride |
| `GET /prompt-overrides` | ListPromptOverrides, newest first, filtered by `profile`, `stage`, `active`, and `used`, paged under the `reads` block |
| `GET /profiles/{profile}/prompts/{stage}` | GetCurrentPrompt |

An override names a versioned profile and a stage the profile runs, and its name is unique
within them. A Command's body holds at most 1 MiB. At most one override of a profile and stage is
active: activating one deactivates the one active before it. An update that moves an active
override to another profile or stage leaves it inactive. Deactivating, deleting, or moving the
active override sends the default again.

## Resolution at attempt start

Each attempt resolves its prompts at its start and runs on them to its end, so a change reaches
only the attempts that start after it. In one repeatable-read transaction, the attempt reads each
stage's active override and marks it used. When a concurrent activation changes an override the
transaction reads, the transaction runs again over the committed change, so the attempt runs the
overrides active before or after the activation, never a mix. Every replica resolves on its own,
with no notification, through the [`runners`](../runners/doc.go) package's Resolver, which
reuses the profile's current runner when the prompts are its own and builds a new pipeline when
they aren't.

Once an attempt has used an override, the override no longer changes: Update and Delete refuse
it with `prompt-override-used`, a 409. It can still be activated and deactivated.

## Reading the current prompt

GetCurrentPrompt returns what an attempt starting now sends for a stage: the active override, if
any; the effective instructions, the override's or else the default's; and the specification.
ListProfiles shows each profile with its active overrides' prompts. Neither marks an override
used.
