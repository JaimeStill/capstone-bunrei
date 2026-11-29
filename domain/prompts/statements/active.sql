--| tier: standard
-- The active prompt override of one profile and stage, if any, which the
-- partial unique index over the active rows holds to one.
SELECT id, profile, stage, name, instructions, active, created_at, updated_at, used_at FROM prompt_override
WHERE profile = {{profile}} AND stage = {{stage}} AND active
