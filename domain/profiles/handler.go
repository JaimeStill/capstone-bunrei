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
// [client.Profile], each profile Bunrei serves with its resolved docinfer Profile, in
// configuration order. logger records the cause of every 5xx the group's error writer sends.
func Routes(service *Service, logger *slog.Logger) *web.Group {
	h := &handler{service: service}
	g := web.NewGroup("/profiles")
	g.SetErrorWriter(web.NewErrorWriter(logger))
	g.HandleErr("GET", "", h.list)
	return g
}

func (h *handler) list(w http.ResponseWriter, _ *http.Request) error {
	return web.WriteJSON(w, http.StatusOK, h.service.List())
}
