--| tier: standard
--| transaction: required
-- The active prompt override of one profile and stage, if any, its row
-- locked for the rest of the transaction, so the attempt start that
-- resolves it marks used the instructions it read. The start reads it
-- under repeatable read, where a row another transaction changed since
-- the snapshot fails the read with a serialization failure rather than
-- dropping the row.
SELECT id, profile, stage, name, instructions, active, created_at, updated_at, used_at FROM prompt_override
WHERE profile = {{profile}} AND stage = {{stage}} AND active
FOR UPDATE
