//go:build integration

package integration_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/standards-lab/go-web-sdk"

	"github.com/JaimeStill/capstone-bunrei/client"
	"github.com/JaimeStill/capstone-bunrei/domain/prompts"
	"github.com/JaimeStill/capstone-bunrei/integration"
	"github.com/JaimeStill/capstone-bunrei/internal/config"
	"github.com/JaimeStill/capstone-bunrei/internal/config/configtest"
	"github.com/JaimeStill/capstone-bunrei/pipelines"
)

const visionSpecification = "Answer in the document's language."

func uniqueProfile(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
}

func withoutStage(t *testing.T, p config.ProfileConfig, stage string) config.ProfileConfig {
	t.Helper()
	var settings map[string]json.RawMessage
	if err := json.Unmarshal(p.Settings, &settings); err != nil {
		t.Fatal(err)
	}
	delete(settings, stage)
	b, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	p.Settings = b
	return p
}

type overrides struct {
	service *prompts.Service
	db      *sql.DB
	profile string
	silent  string
}

func composedPrompts(t *testing.T) *overrides {
	t.Helper()
	full, silent := uniqueProfile("prompts"), uniqueProfile("silent")
	specified := configtest.Profile(full, 1)
	specified.Specification.Vision = visionSpecification
	env := servedProfiles(t, specified, withoutStage(t, configtest.Profile(silent, 1), "transcription"))
	t.Setenv("BUNREI_PROFILES", strings.TrimPrefix(env, "BUNREI_PROFILES="))
	a := integration.Compose(t)
	n := a.Nodes()
	sys, err := a.Graph().Build(n.Schema, n.Prompts)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	start(t, "database", sys.Get(n.Database))
	start(t, "schema", sys.Get(n.Schema))
	return &overrides{service: sys.Get(n.Prompts), db: integration.Database(t), profile: full + "@v1", silent: silent + "@v1"}
}

func (o *overrides) create(t *testing.T, stage client.Stage, name string) client.PromptOverride {
	t.Helper()
	got, err := o.service.Create(context.Background(), client.CreatePromptOverride{
		Profile: o.profile, Stage: stage, Name: name, Instructions: "Describe the image in " + name + " terms.",
	})
	if err != nil {
		t.Fatalf("Create %s: %v", name, err)
	}
	return got
}

func (o *overrides) get(t *testing.T, id string) client.PromptOverride {
	t.Helper()
	got, err := o.service.Get(context.Background(), id)
	if err != nil {
		t.Fatalf("Get %s: %v", id, err)
	}
	return got
}

func (o *overrides) activeIn(t *testing.T, profile string, stage client.Stage) []string {
	t.Helper()
	rows, err := o.db.QueryContext(context.Background(),
		"SELECT id::text FROM prompt_override WHERE profile = $1 AND stage = $2 AND active ORDER BY id", profile, string(stage))
	if err != nil {
		t.Fatalf("read the active overrides: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read the active overrides: %v", err)
	}
	return ids
}

func (o *overrides) markUsed(t *testing.T, id string) {
	t.Helper()
	if _, err := o.db.ExecContext(context.Background(), "UPDATE prompt_override SET used_at = CURRENT_TIMESTAMP WHERE id = $1", id); err != nil {
		t.Fatalf("mark %s used: %v", id, err)
	}
}

func TestPrompts_CreateStoresTheOverrideInactiveAndUnused(t *testing.T) {
	o := composedPrompts(t)
	ctx := context.Background()

	created := o.create(t, client.StageVision, "terse")
	if _, err := uuid.Parse(created.ID); err != nil {
		t.Errorf("ID %q is not a UUID", created.ID)
	}
	if created.Profile != o.profile || created.Stage != client.StageVision || created.Name != "terse" || created.Instructions != "Describe the image in terse terms." {
		t.Errorf("Create = %+v, want the Command's profile, stage, name, and instructions", created)
	}
	if created.Active || created.Used != nil || created.Created.IsZero() || !created.Updated.Equal(created.Created) {
		t.Errorf("Create = %+v, want it inactive, unused, and updated at its creation", created)
	}
	if got := o.get(t, created.ID); got.ID != created.ID || got.Name != created.Name || !got.Created.Equal(created.Created) {
		t.Errorf("Get = %+v, want the created override %+v", got, created)
	}
	if got := o.activeIn(t, o.profile, client.StageVision); len(got) != 0 {
		t.Errorf("active after Create = %v, want none", got)
	}

	if _, err := o.service.Create(ctx, client.CreatePromptOverride{Profile: o.profile, Stage: client.StageVision, Name: "terse", Instructions: "Other."}); !errors.Is(err, prompts.ErrNameTaken) {
		t.Errorf("Create of a taken name = %v, want ErrNameTaken", err)
	}
	if _, err := o.service.Create(ctx, client.CreatePromptOverride{Profile: o.profile, Stage: client.StageTranscription, Name: "terse", Instructions: "Other."}); err != nil {
		t.Errorf("Create of the name in another stage = %v, want it stored", err)
	}
	if _, err := o.service.Create(ctx, client.CreatePromptOverride{Profile: o.silent, Stage: client.StageTranscription, Name: "terse", Instructions: "Other."}); !errors.Is(err, prompts.ErrUnknownProfile) {
		t.Errorf("Create of a stage the profile doesn't run = %v, want ErrUnknownProfile", err)
	}
	unknown := uuid.NewV7().String()
	if _, err := o.service.Get(ctx, unknown); !errors.Is(err, prompts.ErrNotFound) {
		t.Errorf("Get of an unknown ID = %v, want ErrNotFound", err)
	}
	if _, err := o.service.Update(ctx, client.UpdatePromptOverride{ID: unknown, Profile: o.profile, Stage: client.StageVision, Name: "x", Instructions: "y"}); !errors.Is(err, prompts.ErrNotFound) {
		t.Errorf("Update of an unknown ID = %v, want ErrNotFound", err)
	}
	if err := o.service.Delete(ctx, unknown); !errors.Is(err, prompts.ErrNotFound) {
		t.Errorf("Delete of an unknown ID = %v, want ErrNotFound", err)
	}
	if _, err := o.service.Activate(ctx, unknown); !errors.Is(err, prompts.ErrNotFound) {
		t.Errorf("Activate of an unknown ID = %v, want ErrNotFound", err)
	}
	if _, err := o.service.Deactivate(ctx, unknown); !errors.Is(err, prompts.ErrNotFound) {
		t.Errorf("Deactivate of an unknown ID = %v, want ErrNotFound", err)
	}
}

func TestPrompts_ActivationKeepsOneActivePerPair(t *testing.T) {
	o := composedPrompts(t)
	ctx := context.Background()
	a := o.create(t, client.StageVision, "a")
	b := o.create(t, client.StageVision, "b")
	c := o.create(t, client.StageTranscription, "c")

	for _, x := range []client.PromptOverride{a, c} {
		got, err := o.service.Activate(ctx, x.ID)
		if err != nil || !got.Active {
			t.Fatalf("Activate %s = %+v, %v; want it active", x.Name, got, err)
		}
	}
	got, err := o.service.Activate(ctx, b.ID)
	if err != nil || !got.Active {
		t.Fatalf("Activate b = %+v, %v; want it active", got, err)
	}
	if active := o.activeIn(t, o.profile, client.StageVision); !slices.Equal(active, []string{b.ID}) {
		t.Errorf("vision's active = %v, want b alone, %s", active, b.ID)
	}
	if o.get(t, a.ID).Active {
		t.Errorf("a is active after b's activation, want it deactivated")
	}
	if active := o.activeIn(t, o.profile, client.StageTranscription); !slices.Equal(active, []string{c.ID}) {
		t.Errorf("transcription's active = %v, want c alone, %s", active, c.ID)
	}

	again, err := o.service.Activate(ctx, b.ID)
	if err != nil || !again.Active || !again.Updated.Equal(got.Updated) {
		t.Errorf("Activate of the active b = %+v, %v; want it unchanged, %+v", again, err, got)
	}
	off, err := o.service.Deactivate(ctx, b.ID)
	if err != nil || off.Active {
		t.Fatalf("Deactivate b = %+v, %v; want it inactive", off, err)
	}
	if active := o.activeIn(t, o.profile, client.StageVision); len(active) != 0 {
		t.Errorf("vision's active after Deactivate = %v, want none, the default", active)
	}
	still, err := o.service.Deactivate(ctx, b.ID)
	if err != nil || still.Active || !still.Updated.Equal(off.Updated) {
		t.Errorf("Deactivate of the inactive b = %+v, %v; want it unchanged, %+v", still, err, off)
	}

	if _, err := o.db.ExecContext(ctx, "UPDATE prompt_override SET profile = $1 WHERE id = $2", uniqueProfile("gone")+"@v1", a.ID); err != nil {
		t.Fatalf("move a to a profile no longer served: %v", err)
	}
	if _, err := o.service.Activate(ctx, a.ID); !errors.Is(err, prompts.ErrUnknownProfile) {
		t.Errorf("Activate of an override whose profile is no longer served = %v, want ErrUnknownProfile", err)
	}
}

func TestPrompts_CurrentIsTheActiveOverrideElseTheDefault(t *testing.T) {
	o := composedPrompts(t)
	ctx := context.Background()
	want := func(t *testing.T, when string, stage client.Stage, override *client.PromptOverride, instructions, specification string) {
		t.Helper()
		got, err := o.service.Current(ctx, o.profile, stage)
		if err != nil {
			t.Fatalf("Current %s %s: %v", stage, when, err)
		}
		if got.Profile != o.profile || got.Stage != stage || got.Instructions != instructions || got.Specification != specification {
			t.Errorf("Current %s %s = %+v, want instructions %q and specification %q", stage, when, got, instructions, specification)
		}
		switch {
		case override == nil && got.Override != nil:
			t.Errorf("Current %s %s has override %+v, want none, the default", stage, when, *got.Override)
		case override != nil && (got.Override == nil || got.Override.ID != override.ID || !got.Override.Active):
			t.Errorf("Current %s %s has override %+v, want the active %s", stage, when, got.Override, override.ID)
		}
	}

	terse := o.create(t, client.StageVision, "terse")
	want(t, "before activation", client.StageVision, nil, "Describe the image.", visionSpecification)
	want(t, "before activation", client.StageTranscription, nil, "", "")

	if _, err := o.service.Activate(ctx, terse.ID); err != nil {
		t.Fatalf("Activate terse: %v", err)
	}
	want(t, "after activation", client.StageVision, &terse, terse.Instructions, visionSpecification)
	want(t, "after vision's activation", client.StageTranscription, nil, "", "")
	if got := o.get(t, terse.ID); got.Used != nil {
		t.Errorf("terse is used after Current, %v; want Current to mark nothing", got.Used)
	}

	if _, err := o.service.Deactivate(ctx, terse.ID); err != nil {
		t.Fatalf("Deactivate terse: %v", err)
	}
	want(t, "after Deactivate", client.StageVision, nil, "Describe the image.", visionSpecification)

	if _, err := o.service.Current(ctx, uniqueProfile("gone")+"@v1", client.StageVision); !errors.Is(err, prompts.ErrUnknownProfile) {
		t.Errorf("Current of a profile not served = %v, want ErrUnknownProfile", err)
	}
	if _, err := o.service.Current(ctx, o.silent, client.StageTranscription); !errors.Is(err, prompts.ErrUnknownProfile) {
		t.Errorf("Current of a stage the profile doesn't run = %v, want ErrUnknownProfile", err)
	}
	if _, err := o.service.Current(ctx, o.profile, "audio"); !errors.Is(err, prompts.ErrInvalid) {
		t.Errorf("Current of a stage that is neither = %v, want ErrInvalid", err)
	}
}

func TestPrompts_ConcurrentActivationsLeaveExactlyOneActive(t *testing.T) {
	o := composedPrompts(t)
	const n = 8
	var ids []string
	for i := range n {
		ids = append(ids, o.create(t, client.StageVision, fmt.Sprintf("racer-%d", i)).ID)
	}

	for round := range 3 {
		var wg sync.WaitGroup
		errs := make([]error, n)
		for i, id := range ids {
			wg.Go(func() {
				_, errs[i] = o.service.Activate(context.Background(), id)
			})
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Errorf("round %d: Activate racer-%d: %v", round, i, err)
			}
		}
		if active := o.activeIn(t, o.profile, client.StageVision); len(active) != 1 {
			t.Fatalf("round %d: active after %d concurrent activations = %v, want exactly one", round, n, active)
		}
	}
}

func TestPrompts_UpdateMovesAnOverrideBetweenPairs(t *testing.T) {
	o := composedPrompts(t)
	ctx := context.Background()
	a := o.create(t, client.StageVision, "a")
	o.create(t, client.StageTranscription, "taken")
	if _, err := o.service.Activate(ctx, a.ID); err != nil {
		t.Fatalf("Activate a: %v", err)
	}

	renamed, err := o.service.Update(ctx, client.UpdatePromptOverride{ID: a.ID, Profile: o.profile, Stage: client.StageVision, Name: "a2", Instructions: "Reworded."})
	if err != nil {
		t.Fatalf("Update a's name and instructions: %v", err)
	}
	if renamed.Name != "a2" || renamed.Instructions != "Reworded." || !renamed.Active || !renamed.Updated.After(a.Updated) || !renamed.Created.Equal(a.Created) {
		t.Errorf("renamed = %+v, want a2, reworded, still active, updated later, created as before", renamed)
	}

	refusals := []struct {
		name string
		cmd  client.UpdatePromptOverride
		want error
	}{
		{"a name taken in the target pair", client.UpdatePromptOverride{ID: a.ID, Profile: o.profile, Stage: client.StageTranscription, Name: "taken", Instructions: "x"}, prompts.ErrNameTaken},
		{"a stage the target profile doesn't run", client.UpdatePromptOverride{ID: a.ID, Profile: o.silent, Stage: client.StageTranscription, Name: "a2", Instructions: "x"}, prompts.ErrUnknownProfile},
		{"a profile not served", client.UpdatePromptOverride{ID: a.ID, Profile: "standard@v9", Stage: client.StageVision, Name: "a2", Instructions: "x"}, prompts.ErrUnknownProfile},
		{"an empty name", client.UpdatePromptOverride{ID: a.ID, Profile: o.profile, Stage: client.StageVision, Name: "", Instructions: "x"}, prompts.ErrInvalid},
	}
	for _, tc := range refusals {
		if _, err := o.service.Update(ctx, tc.cmd); !errors.Is(err, tc.want) {
			t.Errorf("Update to %s = %v, want %v", tc.name, err, tc.want)
		}
	}
	if got := o.get(t, a.ID); got.Name != "a2" || !got.Active || got.Stage != client.StageVision {
		t.Errorf("a after the refused updates = %+v, want it as renamed", got)
	}

	moved, err := o.service.Update(ctx, client.UpdatePromptOverride{ID: a.ID, Profile: o.profile, Stage: client.StageTranscription, Name: "a2", Instructions: "Reworded."})
	if err != nil {
		t.Fatalf("Update a's stage: %v", err)
	}
	if moved.Stage != client.StageTranscription || moved.Active {
		t.Errorf("moved = %+v, want it in transcription and inactive", moved)
	}
	if active := o.activeIn(t, o.profile, client.StageVision); len(active) != 0 {
		t.Errorf("vision's active after the move = %v, want none, the default", active)
	}

	if _, err := o.service.Activate(ctx, a.ID); err != nil {
		t.Fatalf("Activate the moved a: %v", err)
	}
	across, err := o.service.Update(ctx, client.UpdatePromptOverride{ID: a.ID, Profile: o.silent, Stage: client.StageVision, Name: "a2", Instructions: "Reworded."})
	if err != nil {
		t.Fatalf("Update a's profile: %v", err)
	}
	if across.Profile != o.silent || across.Active {
		t.Errorf("moved across profiles = %+v, want it under %s and inactive", across, o.silent)
	}
	if active := o.activeIn(t, o.profile, client.StageTranscription); len(active) != 0 {
		t.Errorf("transcription's active after the move = %v, want none, the default", active)
	}
}

func TestPrompts_AUsedOverrideRefusesUpdateAndDelete(t *testing.T) {
	o := composedPrompts(t)
	ctx := context.Background()
	used := o.create(t, client.StageVision, "used")
	if _, err := o.service.Activate(ctx, used.ID); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	o.markUsed(t, used.ID)

	if got := o.get(t, used.ID); got.Used == nil {
		t.Errorf("Get of the marked override = %+v, want its used time", got)
	}
	if _, err := o.service.Update(ctx, client.UpdatePromptOverride{ID: used.ID, Profile: o.profile, Stage: client.StageVision, Name: "renamed", Instructions: "x"}); !errors.Is(err, prompts.ErrUsed) {
		t.Errorf("Update of a used override = %v, want ErrUsed", err)
	}
	if err := o.service.Delete(ctx, used.ID); !errors.Is(err, prompts.ErrUsed) {
		t.Errorf("Delete of a used override = %v, want ErrUsed", err)
	}
	if got := o.get(t, used.ID); got.Name != "used" || !got.Active {
		t.Errorf("the used override after the refusals = %+v, want it unchanged", got)
	}
	if got, err := o.service.Deactivate(ctx, used.ID); err != nil || got.Active {
		t.Errorf("Deactivate of a used override = %+v, %v; want it inactive", got, err)
	}

	unused := o.create(t, client.StageVision, "unused")
	if _, err := o.service.Activate(ctx, unused.ID); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	if err := o.service.Delete(ctx, unused.ID); err != nil {
		t.Fatalf("Delete of an active, unused override: %v", err)
	}
	if _, err := o.service.Get(ctx, unused.ID); !errors.Is(err, prompts.ErrNotFound) {
		t.Errorf("Get after Delete = %v, want ErrNotFound", err)
	}
	if active := o.activeIn(t, o.profile, client.StageVision); len(active) != 0 {
		t.Errorf("vision's active after the Delete = %v, want none, the default", active)
	}
}

func TestPrompts_ListPagesNewestFirstUnderItsFilters(t *testing.T) {
	o := composedPrompts(t)
	ctx := context.Background()
	var vision []string
	for i := range 3 {
		vision = append(vision, o.create(t, client.StageVision, fmt.Sprintf("v%d", i)).ID)
	}
	tr := o.create(t, client.StageTranscription, "t")
	if _, err := o.service.Activate(ctx, vision[1]); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	o.markUsed(t, vision[0])

	read := func(q web.Query) ([]string, web.Paging) {
		t.Helper()
		items, paging, err := o.service.List(ctx, q)
		if err != nil {
			t.Fatalf("List %+v: %v", q, err)
		}
		var ids []string
		for _, it := range items {
			ids = append(ids, it.ID)
		}
		return ids, paging
	}
	filter := func(field, value string) web.Filter { return web.Filter{Field: field, Values: []string{value}} }
	byProfile := filter("profile", o.profile)

	first, paging := read(web.Query{Page: 1, Size: 3, Filters: []web.Filter{byProfile}})
	if want := []string{tr.ID, vision[2], vision[1]}; !slices.Equal(first, want) {
		t.Errorf("the first page = %v, want %v, newest first", first, want)
	}
	if !paging.More || paging.Next == "" || paging.Total == nil || *paging.Total != 4 {
		t.Errorf("the first page's paging = %+v, want more, a cursor, and a total of 4", paging)
	}
	rest, paging := read(web.Query{Size: 3, Cursor: paging.Next, Filters: []web.Filter{byProfile}})
	if want := []string{vision[0]}; !slices.Equal(rest, want) || paging.More {
		t.Errorf("the page after the cursor = %v, %+v; want %v and no more", rest, paging, want)
	}

	cases := []struct {
		name    string
		filters []web.Filter
		want    []string
	}{
		{"vision", []web.Filter{byProfile, filter("stage", "vision")}, []string{vision[2], vision[1], vision[0]}},
		{"active", []web.Filter{byProfile, filter("active", "true")}, []string{vision[1]}},
		{"inactive", []web.Filter{byProfile, filter("active", "false")}, []string{tr.ID, vision[2], vision[0]}},
		{"used", []web.Filter{byProfile, filter("used", "true")}, []string{vision[0]}},
		{"unused transcription", []web.Filter{byProfile, filter("stage", "transcription"), filter("used", "false")}, []string{tr.ID}},
	}
	for _, tc := range cases {
		if got, _ := read(web.Query{Page: 1, Size: 10, Filters: tc.filters}); !slices.Equal(got, tc.want) {
			t.Errorf("the %s overrides = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestPrompts_ResolveMarksTheActiveOverridesUsedOnceAndActiveMarksNothing(t *testing.T) {
	o := composedPrompts(t)
	ctx := context.Background()
	terse := o.create(t, client.StageVision, "terse")
	if _, err := o.service.Activate(ctx, terse.ID); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	idle := o.create(t, client.StageTranscription, "idle")
	want := pipelines.Prompts{
		Vision:        &pipelines.Prompt{Instructions: terse.Instructions, Specification: visionSpecification},
		Transcription: &pipelines.Prompt{},
	}

	active, err := o.service.Active(ctx, o.profile)
	if err != nil || !reflect.DeepEqual(active, want) {
		t.Fatalf("Active = %+v, %v; want the override's instructions for vision and transcription's default", active, err)
	}
	if got := o.get(t, terse.ID); got.Used != nil {
		t.Errorf("the override after Active = %+v, want it unused", got)
	}

	resolved, err := o.service.Resolve(ctx, o.profile)
	if err != nil || !reflect.DeepEqual(resolved, want) {
		t.Fatalf("Resolve = %+v, %v; want what Active returned", resolved, err)
	}
	first := o.get(t, terse.ID)
	if first.Used == nil {
		t.Fatalf("the override after Resolve = %+v, want its used time", first)
	}
	if got := o.get(t, idle.ID); got.Used != nil {
		t.Errorf("an inactive override after Resolve = %+v, want it unused", got)
	}
	if _, err := o.service.Resolve(ctx, o.profile); err != nil {
		t.Fatalf("Resolve again: %v", err)
	}
	if again := o.get(t, terse.ID); again.Used == nil || !again.Used.Equal(*first.Used) {
		t.Errorf("the used time after a second Resolve = %v, want the first, %v", again.Used, first.Used)
	}

	silent, err := o.service.Resolve(ctx, o.silent)
	if err != nil || silent.Vision == nil || silent.Vision.Instructions != "Describe the image." || silent.Transcription != nil {
		t.Errorf("Resolve of a profile with no override and no transcription = %+v, %v; want vision's default alone", silent, err)
	}
	if _, err := o.service.Resolve(ctx, "standard@v9"); !errors.Is(err, prompts.ErrUnknownProfile) {
		t.Errorf("Resolve of a profile not served = %v, want ErrUnknownProfile", err)
	}
}

func TestPrompts_ResolveDuringAnActivationResolvesAnOverrideActiveBeforeOrAfterIt(t *testing.T) {
	o := composedPrompts(t)
	ctx := context.Background()
	before := o.create(t, client.StageVision, "before")
	after := o.create(t, client.StageVision, "after")
	if _, err := o.service.Activate(ctx, before.ID); err != nil {
		t.Fatalf("Activate: %v", err)
	}

	swap, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin the activation: %v", err)
	}
	defer func() { _ = swap.Rollback() }()
	var holder int
	if err := swap.QueryRowContext(ctx, "SELECT pg_backend_pid()").Scan(&holder); err != nil {
		t.Fatalf("read the activation's backend: %v", err)
	}
	if _, err := swap.ExecContext(ctx, "SELECT id FROM prompt_override WHERE id = $1 FOR UPDATE", after.ID); err != nil {
		t.Fatalf("lock the override activated: %v", err)
	}
	if _, err := swap.ExecContext(ctx,
		"UPDATE prompt_override SET active = false, updated_at = CURRENT_TIMESTAMP WHERE profile = $1 AND stage = $2 AND active",
		o.profile, string(client.StageVision)); err != nil {
		t.Fatalf("deactivate the pair: %v", err)
	}
	if _, err := swap.ExecContext(ctx,
		"UPDATE prompt_override SET active = true, updated_at = CURRENT_TIMESTAMP WHERE id = $1", after.ID); err != nil {
		t.Fatalf("activate the override: %v", err)
	}

	type result struct {
		prompts pipelines.Prompts
		err     error
	}
	done := make(chan result, 1)
	go func() {
		p, err := o.service.Resolve(ctx, o.profile)
		done <- result{p, err}
	}()

	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int
		if err := o.db.QueryRowContext(ctx,
			"SELECT count(*) FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))", holder).Scan(&waiting); err != nil {
			t.Fatalf("read the backends the activation blocks: %v", err)
		}
		if waiting > 0 {
			break
		}
		select {
		case r := <-done:
			t.Fatalf("Resolve returned %+v, %v before the activation committed, want it to wait on the activation", r.prompts, r.err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("Resolve never waited on the activation")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := swap.Commit(); err != nil {
		t.Fatalf("commit the activation: %v", err)
	}

	r := <-done
	if r.err != nil {
		t.Fatalf("Resolve: %v", r.err)
	}
	ran, idle := before, after
	switch {
	case r.prompts.Vision != nil && r.prompts.Vision.Instructions == after.Instructions:
		ran, idle = after, before
	case r.prompts.Vision != nil && r.prompts.Vision.Instructions == before.Instructions:
	default:
		t.Fatalf("Resolve during the activation = %+v, want the instructions of the override active before or after it, never the default", r.prompts.Vision)
	}
	if got := o.get(t, ran.ID); got.Used == nil {
		t.Errorf("the override Resolve returned, %s, = %+v, want it used", ran.Name, got)
	}
	if got := o.get(t, idle.ID); got.Used != nil {
		t.Errorf("the override Resolve didn't return, %s, = %+v, want it unused", idle.Name, got)
	}
}
