package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/mingo023/zoes-device/device"
)

var errBadRequest = errors.New("bad request")

// features says which optional parts a session has, so a page shows only what works.
func features(sess device.Session) map[string]bool {
	_, apps := sess.(device.Apps)
	_, settings := sess.(device.Settings)
	_, rotate := sess.(device.Rotator)
	_, keys := sess.(device.Keyboard)
	_, logs := sess.(device.Logs)
	_, install := sess.(device.Installer)
	return map[string]bool{"apps": apps, "settings": settings, "rotate": rotate, "keys": keys, "logs": logs, "install": install}
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	reply(w, http.StatusOK, map[string]any{"requirements": s.hub.Requirements(r.Context())})
}

// withApps runs do when the request's device follows its apps, and answers 501 when it can't.
func (s *Server) withApps(w http.ResponseWriter, r *http.Request, do func(device.Apps)) {
	s.with(w, r, func(sess device.Session) {
		a, ok := sess.(device.Apps)
		if !ok {
			reply(w, http.StatusNotImplemented, device.ErrUnsupported)
			return
		}
		do(a)
	})
}

// watchApps streams the app in front as server-sent events, one App per event, until the client leaves.
func (s *Server) watchApps(w http.ResponseWriter, r *http.Request) {
	s.withApps(w, r, func(a device.Apps) {
		ch, err := a.WatchApps(r.Context())
		if err != nil {
			reply(w, status(err), err)
			return
		}
		flush, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, ":\n\n")
		if flush != nil {
			flush.Flush()
		}
		for app := range ch {
			b, _ := json.Marshal(app)
			fmt.Fprintf(w, "data: %s\n\n", b)
			if flush != nil {
				flush.Flush()
			}
		}
	})
}

func (s *Server) appIcon(w http.ResponseWriter, r *http.Request) {
	s.withApps(w, r, func(a device.Apps) {
		png, err := a.AppIcon(r.Context(), r.PathValue("app"))
		if err != nil {
			reply(w, status(err), err)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "max-age=3600")
		w.Write(png)
	})
}

func (s *Server) usage(w http.ResponseWriter, r *http.Request) {
	s.withApps(w, r, func(a device.Apps) {
		pid, _ := strconv.Atoi(r.URL.Query().Get("pid"))
		u, err := a.Usage(r.Context(), device.App{ID: r.URL.Query().Get("app"), PID: pid})
		if err != nil {
			reply(w, status(err), err)
			return
		}
		reply(w, http.StatusOK, u)
	})
}

func (s *Server) withSettings(w http.ResponseWriter, r *http.Request, do func(device.Session, device.Settings)) {
	s.with(w, r, func(sess device.Session) {
		st, ok := sess.(device.Settings)
		if !ok {
			reply(w, http.StatusNotImplemented, device.ErrUnsupported)
			return
		}
		do(sess, st)
	})
}

func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	s.withSettings(w, r, func(_ device.Session, st device.Settings) {
		values, err := st.ReadSettings(r.Context())
		if err != nil {
			reply(w, status(err), err)
			return
		}
		reply(w, http.StatusOK, map[string]any{"settings": st.Settings(), "values": values})
	})
}

func (s *Server) setSetting(w http.ResponseWriter, r *http.Request) {
	var body struct{ Key, Value string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		reply(w, http.StatusBadRequest, err)
		return
	}
	s.withSettings(w, r, func(sess device.Session, st device.Settings) {
		if !device.Allowed(st.Settings(), body.Key, body.Value) {
			reply(w, http.StatusBadRequest, fmt.Errorf("%w: no setting %q with value %q", errBadRequest, body.Key, body.Value))
			return
		}
		s.used(sess)
		if err := st.SetSetting(r.Context(), body.Key, body.Value); err != nil {
			reply(w, status(err), err)
			return
		}
		reply(w, http.StatusOK, map[string]bool{"ok": true})
	})
}
