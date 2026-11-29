--| tier: standard
--| transaction: required
-- Marks one prompt override used, once: a used override keeps the time an
-- attempt start first resolved it.
UPDATE prompt_override SET used_at = CURRENT_TIMESTAMP
WHERE id = {{id:uuid}} AND used_at IS NULL
