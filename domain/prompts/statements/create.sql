--| tier: standard
--| returning: find
-- Inserts one prompt override, inactive and unused, its id minted by the
-- service and its creation and update times the columns' defaults. A name
-- another override of the profile and stage holds is a unique violation
-- of uq_prompt_override_name.
INSERT INTO prompt_override (id, profile, stage, name, instructions)
VALUES ({{id:uuid}}, {{profile}}, {{stage}}, {{name}}, {{instructions}})
