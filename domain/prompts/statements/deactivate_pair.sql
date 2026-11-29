--| tier: standard
--| transaction: required
-- Deactivates the active prompt override of one profile and stage, if
-- any, in the transaction that activates another.
UPDATE prompt_override SET active = false, updated_at = CURRENT_TIMESTAMP
WHERE profile = {{profile}} AND stage = {{stage}} AND active
