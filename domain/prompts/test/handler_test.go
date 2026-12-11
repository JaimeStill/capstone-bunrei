package prompts_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-web-sdk"
	"github.com/standards-lab/sqlate"
	"github.com/standards-lab/sqlate/sqltest"

	"github.com/JaimeStill/capstone-bunrei/client"
	"github.com/JaimeStill/capstone-bunrei/domain/prompts"
	"github.com/JaimeStill/capstone-bunrei/pipelines"
)

const id = "0190f7a2-7c4e-7b3a-9d2e-3f4a5b6c7d8e"

type defaults map[string]pipelines.Prompts

func (d defaults) Prompts(name string) (pipelines.Prompts, bool) {
	p, ok := d[name]
	return p, ok
}

var served = defaults{
	"standard@v1": {Vision: &pipelines.Prompt{Instructions: "Describe the image."}, Transcription: &pipelines.Prompt{}},
	"silent@v1":   {Vision: &pipelines.Prompt{Instructions: "Describe the image."}},
}

func serve(t *testing.T) (*httptest.Server, *sqltest.Recorder) {
	t.Helper()
	pool, rec := sqltest.Open(t)
	service := prompts.New(sqlate.Wrap(pool, sqltest.Dialect{}), served)
	api := web.NewGroup("/api")
	api.Mount(prompts.Routes(service, web.Limits{DefaultSize: 20, MaxSize: 100, Cursor: true}, slog.New(slog.DiscardHandler)))
	api.Mount(prompts.ProfileRoutes(service, slog.New(slog.DiscardHandler)))
	router := web.NewRouter()
	router.Mount(web.NewModule(api))
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	return srv, rec
}

func send(t *testing.T, srv *httptest.Server, method, path string, body []byte) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func create(profile string, stage client.Stage, name, instructions string) []byte {
	b, err := json.Marshal(client.CreatePromptOverride{Profile: profile, Stage: stage, Name: name, Instructions: instructions})
	if err != nil {
		panic(err)
	}
	return b
}

func TestRoutes_RefusalsBeforeTheStoreAreProblems(t *testing.T) {
	update, err := json.Marshal(client.UpdatePromptOverride{
		ID: "0190f7a2-0000-7b3a-9d2e-3f4a5b6c7d8e", Profile: "standard@v1", Stage: client.StageVision, Name: "terse", Instructions: "Be terse.",
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		method string
		path   string
		body   []byte
		status int
		typ    string
	}{
		{"a stage that is neither", "POST", "/api/prompt-overrides", create("standard@v1", "audio", "terse", "Be terse."), http.StatusBadRequest, client.ProblemInvalidRequest},
		{"an empty profile", "POST", "/api/prompt-overrides", create("", client.StageVision, "terse", "Be terse."), http.StatusBadRequest, client.ProblemInvalidRequest},
		{"an empty name", "POST", "/api/prompt-overrides", create("standard@v1", client.StageVision, "", "Be terse."), http.StatusBadRequest, client.ProblemInvalidRequest},
		{"a name past 255 bytes", "POST", "/api/prompt-overrides", create("standard@v1", client.StageVision, strings.Repeat("n", 256), "Be terse."), http.StatusBadRequest, client.ProblemInvalidRequest},
		{"empty instructions", "POST", "/api/prompt-overrides", create("standard@v1", client.StageVision, "terse", ""), http.StatusBadRequest, client.ProblemInvalidRequest},
		{"a profile not served", "POST", "/api/prompt-overrides", create("standard@v9", client.StageVision, "terse", "Be terse."), http.StatusUnprocessableEntity, client.ProblemUnknownProfile},
		{"a stage the profile doesn't run", "POST", "/api/prompt-overrides", create("silent@v1", client.StageTranscription, "terse", "Be terse."), http.StatusUnprocessableEntity, client.ProblemUnknownProfile},
		{"a body that is not the JSON", "POST", "/api/prompt-overrides", []byte(`{"profile":`), http.StatusBadRequest, client.ProblemInvalidRequest},
		{"a body holding invalid UTF-8", "POST", "/api/prompt-overrides", []byte("{\"profile\":\"standard@v1\",\"stage\":\"vision\",\"name\":\"ters\xffe\",\"instructions\":\"Be terse.\"}"), http.StatusBadRequest, client.ProblemInvalidRequest},
		{"a body holding an unpaired surrogate escape", "POST", "/api/prompt-overrides", []byte(`{"profile":"standard@v1","stage":"vision","name":"terse\ud800","instructions":"Be terse."}`), http.StatusBadRequest, client.ProblemInvalidRequest},
		{"a body past the limit", "POST", "/api/prompt-overrides", create("standard@v1", client.StageVision, "terse", strings.Repeat("x", prompts.BodyLimit)), http.StatusRequestEntityTooLarge, client.ProblemContentTooLarge},
		{"a Get of an ID that is not a UUID", "GET", "/api/prompt-overrides/override-1", nil, http.StatusBadRequest, client.ProblemInvalidRequest},
		{"an Update whose body names another override", "PUT", "/api/prompt-overrides/" + id, update, http.StatusBadRequest, client.ProblemInvalidRequest},
		{"a Delete of an ID that is not a UUID", "DELETE", "/api/prompt-overrides/override-1", nil, http.StatusBadRequest, client.ProblemInvalidRequest},
		{"an Activate of an ID that is not a UUID", "POST", "/api/prompt-overrides/override-1/activate", nil, http.StatusBadRequest, client.ProblemInvalidRequest},
		{"a Deactivate of an ID that is not a UUID", "POST", "/api/prompt-overrides/override-1/deactivate", nil, http.StatusBadRequest, client.ProblemInvalidRequest},
		{"a list by a stage that is neither", "GET", "/api/prompt-overrides?stage=audio", nil, http.StatusBadRequest, client.ProblemInvalidRequest},
		{"a list by a filter it doesn't take", "GET", "/api/prompt-overrides?name=terse", nil, http.StatusBadRequest, client.ProblemInvalidRequest},
		{"a list by an operator", "GET", "/api/prompt-overrides?profile[ne]=standard@v1", nil, http.StatusBadRequest, client.ProblemInvalidRequest},
		{"a list by active that is not a boolean", "GET", "/api/prompt-overrides?active=maybe", nil, http.StatusBadRequest, client.ProblemInvalidRequest},
		{"a list by used that is not a boolean", "GET", "/api/prompt-overrides?used=maybe", nil, http.StatusBadRequest, client.ProblemInvalidRequest},
		{"a list with a sort", "GET", "/api/prompt-overrides?sort=name", nil, http.StatusBadRequest, client.ProblemInvalidRequest},
		{"a list past the largest size", "GET", "/api/prompt-overrides?size=101", nil, http.StatusBadRequest, client.ProblemInvalidRequest},
		{"a list after a cursor it didn't issue", "GET", "/api/prompt-overrides?cursor=bm90LWEtY3Vyc29y", nil, http.StatusBadRequest, client.ProblemInvalidRequest},
		{"a current prompt of a stage that is neither", "GET", "/api/profiles/standard@v1/prompts/audio", nil, http.StatusBadRequest, client.ProblemInvalidRequest},
		{"a current prompt of a profile not served", "GET", "/api/profiles/standard%40v9/prompts/vision", nil, http.StatusUnprocessableEntity, client.ProblemUnknownProfile},
		{"a current prompt of a stage the profile doesn't run", "GET", "/api/profiles/silent%40v1/prompts/transcription", nil, http.StatusUnprocessableEntity, client.ProblemUnknownProfile},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, rec := serve(t)
			resp := send(t, srv, tc.method, tc.path, tc.body)
			if resp.StatusCode != tc.status {
				b, _ := io.ReadAll(resp.Body)
				t.Fatalf("status = %d, want %d; body %s", resp.StatusCode, tc.status, b)
			}
			var p web.Problem
			if err := json.NewDecoder(resp.Body).Decode(&p); err != nil {
				t.Fatalf("decode the problem: %v", err)
			}
			if p.Type != tc.typ || p.Detail == "" {
				t.Errorf("problem = %+v, want type %s and a detail", p, tc.typ)
			}
			if calls := rec.Calls(); len(calls) != 0 {
				t.Errorf("the refusal reached the store: %v", calls)
			}
		})
	}
}

func TestRoutes_CreateDecodesUTF8AndPairedSurrogates(t *testing.T) {
	srv, rec := serve(t)
	send(t, srv, "POST", "/api/prompt-overrides", []byte(`{"profile":"standard@v1","stage":"vision","name":"tersé \ud83d\ude00","instructions":"Be terse."}`))
	inserts := rec.SQL(sqltest.OpExec)
	calls := rec.Calls()
	if len(inserts) != 1 || !strings.HasPrefix(inserts[0], "INSERT INTO prompt_override") ||
		!slices.ContainsFunc(calls, func(c sqltest.Call) bool { return slices.Contains(c.Args, any("tersé 😀")) }) {
		t.Errorf("store calls = %v, want one insert of the name tersé 😀", calls)
	}
}
