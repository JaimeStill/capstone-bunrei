-- The prompt overrides, each keyed by the UUIDv7 its creation mints: the
-- versioned profile name and the stage, vision or transcription, whose
-- instructions it replaces, its name, unique within its profile and stage,
-- and its instructions. At most one override of a profile and stage is
-- active, which the partial unique index over the active rows holds; a
-- pair with none active sends its default instructions. created_at and
-- updated_at are the times of its creation and its last change; used_at,
-- NULL until an attempt start first resolves it, marks it used, after
-- which it no longer changes. The index on (created_at, id) serves the
-- list read, newest first.
CREATE TABLE prompt_override (
    id           uuid        PRIMARY KEY,
    profile      text        NOT NULL,
    stage        text        NOT NULL,
    name         text        NOT NULL,
    instructions text        NOT NULL,
    active       boolean     NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at   timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    used_at      timestamptz,
    CONSTRAINT uq_prompt_override_name UNIQUE (profile, stage, name),
    CONSTRAINT cc_prompt_override_profile CHECK (profile <> ''),
    CONSTRAINT cc_prompt_override_stage CHECK (stage IN ('vision', 'transcription')),
    CONSTRAINT cc_prompt_override_name CHECK (name <> '' AND octet_length(name) <= 255),
    CONSTRAINT cc_prompt_override_instructions CHECK (instructions <> '')
);

CREATE UNIQUE INDEX uq_prompt_override_active ON prompt_override (profile, stage) WHERE active;

CREATE INDEX ix_prompt_override_created_at ON prompt_override (created_at, id);
