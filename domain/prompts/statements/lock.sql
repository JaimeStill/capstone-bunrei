--| tier: standard
--| transaction: required
-- One prompt override by its id, its row locked for the rest of the
-- transaction, so a change decided from it, such as the refusal of a used
-- override, holds until the transaction ends.
SELECT id, profile, stage, name, instructions, active, created_at, updated_at, used_at FROM prompt_override
WHERE id = {{id:uuid}}
FOR UPDATE
