--| tier: standard
-- One prompt override by its id, as the reads return it.
SELECT id, profile, stage, name, instructions, active, created_at, updated_at, used_at FROM prompt_override
WHERE id = {{id:uuid}}
