--| tier: standard
--| returning: find
-- Sets one prompt override's profile, stage, name, and instructions, and
-- its update time. It stays active only while its profile and stage stay
-- the same, each compared with the row's value before the update, so an
-- active override moved to another pair arrives inactive. A name another
-- override of the profile and stage holds is a unique violation of
-- uq_prompt_override_name.
UPDATE prompt_override
SET profile = {{profile}}, stage = {{stage}}, name = {{name}}, instructions = {{instructions}},
    active = active AND profile = {{profile}} AND stage = {{stage}},
    updated_at = CURRENT_TIMESTAMP
WHERE id = {{id:uuid}}
