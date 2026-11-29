package profiles_test

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/standards-lab/go-web-sdk"

	"github.com/JaimeStill/capstone-bunrei/client"
	"github.com/JaimeStill/capstone-bunrei/domain/profiles"
)

func get(t *testing.T, p pipelines, r *resolver) *http.Response {
	t.Helper()
	api := web.NewGroup("/api")
	api.Mount(profiles.Routes(profiles.New(p, r), slog.New(slog.DiscardHandler)))
	router := web.NewRouter()
	router.Mount(web.NewModule(api))
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	resp, err := http.Get(srv.URL + "/api/profiles")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func TestRoutes_ListProfilesAnswersABareArray(t *testing.T) {
	resp := get(t, served(), current())
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 200; body %s", resp.StatusCode, b)
	}
	if ct := resp.Header.Get("Content-Type"); ct != web.JSONMediaType {
		t.Errorf("Content-Type = %q, want %s", ct, web.JSONMediaType)
	}
	var got []client.Profile
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode the profiles: %v", err)
	}
	want, err := profiles.New(served(), current()).List(t.Context())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("profiles = %+v, want %+v", got, want)
	}
}

func TestRoutes_ListProfilesOfNoneIsAnEmptyArray(t *testing.T) {
	resp := get(t, pipelines{}, current())
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read the body: %v", err)
	}
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(b)) != "[]" {
		t.Errorf("status %d, body %q; want 200 and []", resp.StatusCode, b)
	}
}

func TestRoutes_ListProfilesAnswersAFailedResolutionWith500(t *testing.T) {
	r := current()
	r.err = errors.New("the database is gone")
	resp := get(t, served(), r)
	if resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", resp.StatusCode)
	}
}
