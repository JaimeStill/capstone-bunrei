--| tier: standard
--| returning: find
-- Sets whether one prompt override is active, and its update time, only
-- when that changes it. Activating an override while another of its
-- profile and stage is active is a unique violation of
-- uq_prompt_override_active.
UPDATE prompt_override SET active = {{active:boolean}}, updated_at = CURRENT_TIMESTAMP
WHERE id = {{id:uuid}} AND active <> {{active:boolean}}
