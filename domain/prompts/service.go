package prompts

import (
	"context"
	"fmt"
	"strconv"
	"uuid"

	"github.com/standards-lab/go-web-sdk"
	"github.com/standards-lab/sqlate"
	"github.com/standards-lab/sqlate/query"

	"github.com/JaimeStill/capstone-bunrei/client"
	"github.com/JaimeStill/capstone-bunrei/pipelines"
)

const maxName = 255

// Defaults is the lookup of the default prompts of the profiles Bunrei serves.
type Defaults interface {
	// Prompts returns the default prompts of the profile name names, a versioned profile name,
	// each stage's nil when the profile doesn't run it, and whether Bunrei serves the profile.
	Prompts(name string) (pipelines.Prompts, bool)
}

// Service is the prompt overrides' Commands and Queries: it stores each override in PostgreSQL,
// keyed by the UUIDv7 it mints, and keeps at most one override of a profile and stage active.
type Service struct {
	store    *store
	defaults Defaults
}

// New constructs the service over db, the session the prompt_override table is migrated in, and
// defaults, the lookup of the profiles an override may name and the stages each runs.
// Construction compiles the statements and performs no I/O. A nil dependency is a wiring defect
// and panics.
func New(db *sqlate.DB, defaults Defaults) *Service {
	switch {
	case db == nil:
		panic("prompts: nil db")
	case defaults == nil:
		panic("prompts: nil defaults")
	}
	return &Service{store: newStore(db), defaults: defaults}
}

// Create stores cmd's override, inactive and unused, and returns it. It refuses an override
// missing its profile, name, or instructions, with a name past 255 bytes, or with a stage other
// than [client.StageVision] and [client.StageTranscription] with ErrInvalid; a profile the
// lookup doesn't serve, or a stage that profile doesn't run, with ErrUnknownProfile; and a name
// another override of the profile and stage holds with ErrNameTaken.
func (s *Service) Create(ctx context.Context, cmd client.CreatePromptOverride) (client.PromptOverride, error) {
	o := override{Profile: cmd.Profile, Stage: cmd.Stage, Name: cmd.Name, Instructions: cmd.Instructions}
	if err := s.check(o); err != nil {
		return client.PromptOverride{}, err
	}
	r, err := s.store.insert(ctx, o)
	if err != nil {
		return client.PromptOverride{}, fmt.Errorf("create prompt override: %w", err)
	}
	return r.override(), nil
}

// Update sets the profile, stage, name, and instructions of the override cmd's ID names to cmd's
// and returns it. An active override given another profile or stage arrives inactive, and its
// old pair sends its default again. It refuses as [Service.Create] does, an ID that is not a UUID
// with ErrInvalid, an unknown override with ErrNotFound, and an override an attempt start has
// resolved with ErrUsed, the override's row locked from the check through the change.
func (s *Service) Update(ctx context.Context, cmd client.UpdatePromptOverride) (client.PromptOverride, error) {
	id, err := canonical(cmd.ID)
	if err != nil {
		return client.PromptOverride{}, err
	}
	o := override{Profile: cmd.Profile, Stage: cmd.Stage, Name: cmd.Name, Instructions: cmd.Instructions}
	if err := s.check(o); err != nil {
		return client.PromptOverride{}, err
	}
	r, err := s.store.change(ctx, id, o)
	if err != nil {
		return client.PromptOverride{}, fmt.Errorf("update prompt override %s: %w", id, err)
	}
	return r.override(), nil
}

// Delete deletes the override id names, active or not; an active one's pair sends its default
// again. It refuses an ID that is not a UUID with ErrInvalid, an unknown override with
// ErrNotFound, and an override an attempt start has resolved with ErrUsed, the override's row
// locked from the check through the delete.
func (s *Service) Delete(ctx context.Context, id string) error {
	id, err := canonical(id)
	if err != nil {
		return err
	}
	if err := s.store.remove(ctx, id); err != nil {
		return fmt.Errorf("delete prompt override %s: %w", id, err)
	}
	return nil
}

// Activate makes the override id names its profile and stage's one active override, deactivating
// the one active before it in the same transaction, and returns it. An override already active is
// returned unchanged. Of concurrent activations of one pair's overrides, each that meets
// another's commit at the pair's partial unique index runs again after it, so the pair is left
// with exactly one active. It refuses an ID that is not a UUID with ErrInvalid, an unknown
// override with ErrNotFound, and an override whose profile the lookup no longer serves, or whose
// stage that profile no longer runs, with ErrUnknownProfile.
func (s *Service) Activate(ctx context.Context, id string) (client.PromptOverride, error) {
	id, err := canonical(id)
	if err != nil {
		return client.PromptOverride{}, err
	}
	r, err := s.store.activate(ctx, id, func(r row) error {
		return s.runs(r.Profile, client.Stage(r.Stage))
	})
	if err != nil {
		return client.PromptOverride{}, fmt.Errorf("activate prompt override %s: %w", id, err)
	}
	return r.override(), nil
}

// Deactivate makes the override id names inactive, so its profile and stage send their default,
// and returns it. An override already inactive is returned unchanged. It refuses an ID that is
// not a UUID with ErrInvalid and an unknown override with ErrNotFound.
func (s *Service) Deactivate(ctx context.Context, id string) (client.PromptOverride, error) {
	id, err := canonical(id)
	if err != nil {
		return client.PromptOverride{}, err
	}
	r, err := s.store.deactivateOne(ctx, id)
	if err != nil {
		return client.PromptOverride{}, fmt.Errorf("deactivate prompt override %s: %w", id, err)
	}
	return r.override(), nil
}

// Get returns the override id names. It refuses an ID that is not a UUID with ErrInvalid and an
// unknown override with ErrNotFound.
func (s *Service) Get(ctx context.Context, id string) (client.PromptOverride, error) {
	id, err := canonical(id)
	if err != nil {
		return client.PromptOverride{}, err
	}
	r, err := s.store.get(ctx, id)
	if err != nil {
		return client.PromptOverride{}, fmt.Errorf("get prompt override %s: %w", id, err)
	}
	return r.override(), nil
}

// List returns the page of overrides q addresses, newest first, and its paging. Each of q's
// filters takes one value and no operator: profile, a versioned profile name; stage, vision or
// transcription; active, true or false; and used, true for the used overrides and false for the
// unused ones. A sort, another filter, a filter with an operator or with other values, and a
// cursor the read didn't issue for the same filters are ErrInvalid.
func (s *Service) List(ctx context.Context, q web.Query) ([]client.PromptOverride, web.Paging, error) {
	if len(q.Sort) > 0 {
		return nil, web.Paging{}, fmt.Errorf("%w: the overrides are listed newest first and take no sort", ErrInvalid)
	}
	filters, err := directives(q.Filters)
	if err != nil {
		return nil, web.Paging{}, err
	}
	rows, paging, err := s.store.page(ctx, filters, q)
	if err != nil {
		return nil, web.Paging{}, fmt.Errorf("list prompt overrides: %w", err)
	}
	list := make([]client.PromptOverride, 0, len(rows))
	for _, r := range rows {
		list = append(list, r.override())
	}
	return list, paging, nil
}

// Current returns the prompt profile, a versioned profile name, sends for stage now: the active
// override, nil when the default applies; the effective instructions, the override's or else the
// profile's default; and the profile's configured specification for the stage. It reads and
// marks nothing used. It refuses a stage other than [client.StageVision] and
// [client.StageTranscription] with ErrInvalid, and a profile the lookup doesn't serve, or a stage
// that profile doesn't run, with ErrUnknownProfile.
func (s *Service) Current(ctx context.Context, profile string, stage client.Stage) (client.CurrentPrompt, error) {
	if err := checkStage(stage); err != nil {
		return client.CurrentPrompt{}, err
	}
	def, err := s.prompt(profile, stage)
	if err != nil {
		return client.CurrentPrompt{}, err
	}
	r, err := s.store.activeFor(ctx, profile, stage)
	if err != nil {
		return client.CurrentPrompt{}, fmt.Errorf("read the current prompt of %s %s: %w", profile, stage, err)
	}
	current := client.CurrentPrompt{
		Profile: profile, Stage: stage, Instructions: def.Instructions, Specification: def.Specification,
	}
	if r != nil {
		o := r.override()
		current.Override = &o
		current.Instructions = o.Instructions
	}
	return current, nil
}

// Resolve returns the prompts profile, a versioned profile name, sends now, as an attempt start
// resolves them: each stage the profile runs as its default prompt, the active override's
// instructions in place of the default instructions when the stage has one, beside the stage's
// configured specification. In one repeatable-read transaction it reads each stage's active
// override, its row locked, and marks it used, keeping the time of an override already used; from
// then on Update and Delete refuse it. A read that meets a concurrent change to an override it
// locks fails the transaction, which runs again over the committed change, so the attempt
// resolves the overrides active before or after an activation, never a state between them. It
// refuses a profile the lookup doesn't serve with ErrUnknownProfile.
func (s *Service) Resolve(ctx context.Context, profile string) (pipelines.Prompts, error) {
	return s.resolve(ctx, profile, s.store.use)
}

// Active returns the prompts profile sends now, as [Service.Resolve] does, and marks nothing
// used.
func (s *Service) Active(ctx context.Context, profile string) (pipelines.Prompts, error) {
	return s.resolve(ctx, profile, s.store.actives)
}

func (s *Service) resolve(ctx context.Context, profile string, read func(context.Context, string, []client.Stage) (map[client.Stage]row, error)) (pipelines.Prompts, error) {
	defaults, ok := s.defaults.Prompts(profile)
	if !ok {
		return pipelines.Prompts{}, fmt.Errorf("%w: %q is not served", ErrUnknownProfile, profile)
	}
	var stages []client.Stage
	if defaults.Vision != nil {
		stages = append(stages, client.StageVision)
	}
	if defaults.Transcription != nil {
		stages = append(stages, client.StageTranscription)
	}
	found, err := read(ctx, profile, stages)
	if err != nil {
		return pipelines.Prompts{}, fmt.Errorf("resolve the prompts of %s: %w", profile, err)
	}
	return pipelines.Prompts{
		Vision:        effective(defaults.Vision, found, client.StageVision),
		Transcription: effective(defaults.Transcription, found, client.StageTranscription),
	}, nil
}

func effective(def *pipelines.Prompt, found map[client.Stage]row, stage client.Stage) *pipelines.Prompt {
	if def == nil {
		return nil
	}
	p := *def
	if r, ok := found[stage]; ok {
		p.Instructions = r.Instructions
	}
	return &p
}

func directives(filters []web.Filter) ([]query.Filter, error) {
	out := make([]query.Filter, 0, len(filters))
	for _, f := range filters {
		if f.Op != "" || len(f.Values) != 1 {
			return nil, fmt.Errorf("%w: filter %s takes one value and no operator", ErrInvalid, f.Field)
		}
		v := f.Values[0]
		switch f.Field {
		case "profile":
			out = append(out, query.Filter{Field: "profile", Op: query.OpEq, Value: v})
		case "stage":
			if err := checkStage(client.Stage(v)); err != nil {
				return nil, err
			}
			out = append(out, query.Filter{Field: "stage", Op: query.OpEq, Value: v})
		case "active":
			b, err := strconv.ParseBool(v)
			if err != nil {
				return nil, fmt.Errorf("%w: active %q is not true or false", ErrInvalid, v)
			}
			out = append(out, query.Filter{Field: "active", Op: query.OpEq, Value: b})
		case "used":
			b, err := strconv.ParseBool(v)
			if err != nil {
				return nil, fmt.Errorf("%w: used %q is not true or false", ErrInvalid, v)
			}
			op := query.OpIsNull
			if b {
				op = query.OpIsNotNull
			}
			out = append(out, query.Filter{Field: "used_at", Op: op})
		default:
			return nil, fmt.Errorf("%w: no filter %q; the filters are profile, stage, active, and used", ErrInvalid, f.Field)
		}
	}
	return out, nil
}

func (s *Service) check(o override) error {
	if err := checkStage(o.Stage); err != nil {
		return err
	}
	switch {
	case o.Profile == "":
		return fmt.Errorf("%w: the profile is required", ErrInvalid)
	case o.Name == "":
		return fmt.Errorf("%w: the name is required", ErrInvalid)
	case len(o.Name) > maxName:
		return fmt.Errorf("%w: the name is %d bytes, past %d", ErrInvalid, len(o.Name), maxName)
	case o.Instructions == "":
		return fmt.Errorf("%w: the instructions are required", ErrInvalid)
	}
	return s.runs(o.Profile, o.Stage)
}

func (s *Service) runs(profile string, stage client.Stage) error {
	_, err := s.prompt(profile, stage)
	return err
}

func (s *Service) prompt(profile string, stage client.Stage) (pipelines.Prompt, error) {
	p, ok := s.defaults.Prompts(profile)
	if !ok {
		return pipelines.Prompt{}, fmt.Errorf("%w: %q is not served", ErrUnknownProfile, profile)
	}
	def := p.Vision
	if stage == client.StageTranscription {
		def = p.Transcription
	}
	if def == nil {
		return pipelines.Prompt{}, fmt.Errorf("%w: %q doesn't run %s", ErrUnknownProfile, profile, stage)
	}
	return *def, nil
}

func checkStage(stage client.Stage) error {
	switch stage {
	case client.StageVision, client.StageTranscription:
		return nil
	}
	return fmt.Errorf("%w: stage %q is not %s or %s", ErrInvalid, stage, client.StageVision, client.StageTranscription)
}

func canonical(id string) (string, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return "", fmt.Errorf("%w: prompt override ID %q is not a UUID", ErrInvalid, id)
	}
	return u.String(), nil
}
