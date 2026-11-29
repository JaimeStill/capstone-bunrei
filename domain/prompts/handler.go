package prompts

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/standards-lab/go-web-sdk"

	"github.com/JaimeStill/capstone-bunrei/client"
)

// BodyLimit is the most bytes a CreatePromptOverride's or an UpdatePromptOverride's body may
// hold.
const BodyLimit = 1 << 20

type handler struct {
	service *Service
	limits  web.Limits
}

// Routes builds the prompt overrides' route group, /prompt-overrides: POST is
// CreatePromptOverride, a body of [client.CreatePromptOverride]'s JSON, answered 201 with the
// override and its Location; GET is ListPromptOverrides, answered 200 with go-web-sdk's Page of
// [client.PromptOverride], paged under limits and filtered by the profile, stage, active, and
// used query parameters; GET /{id} is GetPromptOverride, answered 200 with the override; PUT
// /{id} is UpdatePromptOverride, a body of [client.UpdatePromptOverride]'s JSON, its id member
// {id} or empty, answered 200 with the override; DELETE /{id} is DeletePromptOverride, answered
// 204; and POST /{id}/activate and POST /{id}/deactivate are ActivatePromptOverride and
// DeactivatePromptOverride, each answered 200 with the override. A body is bounded at
// [BodyLimit]. logger records the cause of every 5xx the group's error writer sends. A refusal
// is a problem whose type is one of client's Problem constants: a body that is not the JSON, a
// malformed query parameter, an id member other than {id}, or [ErrInvalid],
// [client.ProblemInvalidRequest]; ErrTooLarge, [client.ProblemContentTooLarge];
// ErrUnknownProfile, [client.ProblemUnknownProfile]; ErrNotFound,
// [client.ProblemPromptOverrideNotFound]; ErrNameTaken, [client.ProblemPromptOverrideNameTaken];
// and ErrUsed, [client.ProblemPromptOverrideUsed].
func Routes(service *Service, limits web.Limits, logger *slog.Logger) *web.Group {
	h := &handler{service: service, limits: limits}
	ew := web.NewErrorWriter(logger, status)
	ew.Detail(http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity)
	g := web.NewGroup("/prompt-overrides")
	g.SetErrorWriter(ew)
	g.HandleErr("POST", "", h.create)
	g.HandleErr("GET", "", h.list)
	g.HandleErr("GET", "/{id}", h.get)
	g.HandleErr("PUT", "/{id}", h.update)
	g.HandleErr("DELETE", "/{id}", h.delete)
	g.HandleErr("POST", "/{id}/activate", h.activate)
	g.HandleErr("POST", "/{id}/deactivate", h.deactivate)
	return g
}

// ProfileRoutes builds the GetCurrentPrompt route group, /profiles, whose GET
// /profiles/{profile}/prompts/{stage} is GetCurrentPrompt of the versioned profile name {profile}
// and the stage {stage}, answered 200 with [client.CurrentPrompt]. logger records the cause of
// every 5xx the group's error writer sends. A refusal is a problem whose type is one of client's
// Problem constants: ErrInvalid, [client.ProblemInvalidRequest]; and ErrUnknownProfile,
// [client.ProblemUnknownProfile].
func ProfileRoutes(service *Service, logger *slog.Logger) *web.Group {
	h := &handler{service: service}
	ew := web.NewErrorWriter(logger, status)
	ew.Detail(http.StatusUnprocessableEntity)
	g := web.NewGroup("/profiles")
	g.SetErrorWriter(ew)
	g.HandleErr("GET", "/{profile}/prompts/{stage}", h.current)
	return g
}

func (h *handler) create(w http.ResponseWriter, r *http.Request) error {
	cmd, err := decode[client.CreatePromptOverride](w, r)
	if err != nil {
		return err
	}
	o, err := h.service.Create(r.Context(), cmd)
	if err != nil {
		return err
	}
	w.Header().Set("Location", r.URL.Path+"/"+o.ID)
	return web.WriteJSON(w, http.StatusCreated, o)
}

func (h *handler) list(w http.ResponseWriter, r *http.Request) error {
	q, err := web.ParseQuery(r.URL.Query(), h.limits)
	if qe, ok := errors.AsType[*web.QueryError](err); ok {
		return fmt.Errorf("%w: %s", ErrInvalid, qe.Error())
	}
	if err != nil {
		return err
	}
	items, paging, err := h.service.List(r.Context(), q)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusOK, web.NewPage(items, q, paging))
}

func (h *handler) get(w http.ResponseWriter, r *http.Request) error {
	o, err := h.service.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusOK, o)
}

func (h *handler) update(w http.ResponseWriter, r *http.Request) error {
	cmd, err := decode[client.UpdatePromptOverride](w, r)
	if err != nil {
		return err
	}
	id := r.PathValue("id")
	if cmd.ID != "" && cmd.ID != id {
		return fmt.Errorf("%w: the body names override %q, the path %q", ErrInvalid, cmd.ID, id)
	}
	cmd.ID = id
	o, err := h.service.Update(r.Context(), cmd)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusOK, o)
}

func (h *handler) delete(w http.ResponseWriter, r *http.Request) error {
	if err := h.service.Delete(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *handler) activate(w http.ResponseWriter, r *http.Request) error {
	o, err := h.service.Activate(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusOK, o)
}

func (h *handler) deactivate(w http.ResponseWriter, r *http.Request) error {
	o, err := h.service.Deactivate(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusOK, o)
}

func (h *handler) current(w http.ResponseWriter, r *http.Request) error {
	p, err := h.service.Current(r.Context(), r.PathValue("profile"), client.Stage(r.PathValue("stage")))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusOK, p)
}

func decode[T any](w http.ResponseWriter, r *http.Request) (T, error) {
	cmd, err := web.DecodeJSON[T](w, r, BodyLimit)
	if be, ok := errors.AsType[*web.BodyError](err); ok {
		if be.TooLarge {
			return cmd, fmt.Errorf("%w: the body %s", ErrTooLarge, be.Reason)
		}
		return cmd, fmt.Errorf("%w: %s", ErrInvalid, be.Error())
	}
	return cmd, err
}

func status(err error) (web.Problem, bool) {
	for _, p := range []struct {
		err    error
		typ    string
		status int
	}{
		{ErrInvalid, client.ProblemInvalidRequest, http.StatusBadRequest},
		{ErrTooLarge, client.ProblemContentTooLarge, http.StatusRequestEntityTooLarge},
		{ErrUnknownProfile, client.ProblemUnknownProfile, http.StatusUnprocessableEntity},
		{ErrNotFound, client.ProblemPromptOverrideNotFound, http.StatusNotFound},
		{ErrNameTaken, client.ProblemPromptOverrideNameTaken, http.StatusConflict},
		{ErrUsed, client.ProblemPromptOverrideUsed, http.StatusConflict},
	} {
		if errors.Is(err, p.err) {
			return web.Problem{Type: p.typ, Status: p.status}, true
		}
	}
	return web.Problem{}, false
}
