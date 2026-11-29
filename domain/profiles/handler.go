package profiles

import (
	"log/slog"
	"net/http"

	"github.com/standards-lab/go-web-sdk"
)

type handler struct {
	service *Service
}

// Routes builds the layer's route group, /profiles, whose GET is ListProfiles: a JSON array of
// [client.Profile], each profile Bunrei serves with the resolved docinfer Profile of the prompts
// active now, in configuration order; a resolution that fails is a 500. logger records the cause
// of every 5xx the group's error writer sends.
func Routes(service *Service, logger *slog.Logger) *web.Group {
	h := &handler{service: service}
	g := web.NewGroup("/profiles")
	g.SetErrorWriter(web.NewErrorWriter(logger))
	g.HandleErr("GET", "", h.list)
	return g
}

func (h *handler) list(w http.ResponseWriter, r *http.Request) error {
	list, err := h.service.List(r.Context())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusOK, list)
}
