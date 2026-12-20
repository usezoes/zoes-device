package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/mingo023/zoes-device/device"
)

func (s *Server) shutdown(w http.ResponseWriter, r *http.Request) {
	if err := s.hub.Shutdown(r.Context(), r.PathValue("id")); err != nil {
		reply(w, status(err), err)
		return
	}
	reply(w, http.StatusOK, map[string]bool{"ok": true})
}

// erase answers the id the device has now that it is off.
func (s *Server) erase(w http.ResponseWriter, r *http.Request) {
	id, err := s.hub.Erase(r.Context(), r.PathValue("id"))
	if err != nil {
		reply(w, status(err), err)
		return
	}
	reply(w, http.StatusOK, map[string]string{"id": id})
}

// offers is the devices create can add.
func (s *Server) offers(w http.ResponseWriter, r *http.Request) {
	reply(w, http.StatusOK, map[string]any{"offers": s.hub.Offers(r.Context())})
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	var body struct{ Platform device.Platform }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		reply(w, http.StatusBadRequest, errors.New("which platform?"))
		return
	}
	info, err := s.hub.Create(r.Context(), body.Platform)
	if err != nil {
		reply(w, status(err), err)
		return
	}
	reply(w, http.StatusOK, info)
}
