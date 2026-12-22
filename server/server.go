// Package server serves the device page and its API. Mount it where you like: every address the page uses is
// relative, so it works under a prefix such as pocketd's /sim/<token>/.
package server

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/coder/websocket"
	"github.com/mingo023/zoes-device/device"
	"github.com/mingo023/zoes-device/hub"
	"github.com/mingo023/zoes-device/live"
)

//go:embed web
var webFS embed.FS

type Options struct {
	// ShotsDir is where screenshots the page saves for its host go; empty keeps them in memory only.
	ShotsDir string
	// OriginPatterns are hosts besides the request's own that may open the stream socket, as in
	// websocket.AcceptOptions.
	OriginPatterns []string
	// OnInput, when set, is called before each touch, key, button or setting from a viewer reaches device.
	OnInput func(device string)
	// MaxBitrate caps a viewer's stream; 0 means 10 Mbps.
	MaxBitrate int
	Log        *slog.Logger
}

type Server struct {
	hub  *hub.Hub
	opts Options
	mux  *http.ServeMux
}

func New(h *hub.Hub, opts Options) *Server {
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	if opts.MaxBitrate == 0 {
		opts.MaxBitrate = 10_000_000
	}
	s := &Server{hub: h, opts: opts, mux: http.NewServeMux()}
	web, _ := fs.Sub(webFS, "web")
	s.mux.Handle("GET /", noStore(http.FileServerFS(web)))
	s.mux.HandleFunc("GET /api/devices", s.devices)
	s.mux.HandleFunc("GET /api/devices/{id}/stream", s.stream)
	s.mux.HandleFunc("GET /api/devices/{id}/screenshot", s.screenshot)
	s.mux.HandleFunc("POST /api/devices/{id}/screenshot", s.saveScreenshot)
	s.mux.HandleFunc("GET /api/devices/{id}/ui", s.ui)
	s.mux.HandleFunc("POST /api/devices/{id}/input", s.input)
	s.mux.HandleFunc("GET /api/setup", s.setup)
	s.mux.HandleFunc("GET /api/new", s.offers)
	s.mux.HandleFunc("POST /api/new", s.create)
	s.mux.HandleFunc("POST /api/devices/{id}/shutdown", s.shutdown)
	s.mux.HandleFunc("POST /api/devices/{id}/erase", s.erase)
	s.mux.HandleFunc("GET /api/devices/{id}/app", s.watchApps)
	s.mux.HandleFunc("GET /api/devices/{id}/apps/{app}/icon", s.appIcon)
	s.mux.HandleFunc("GET /api/devices/{id}/usage", s.usage)
	s.mux.HandleFunc("GET /api/devices/{id}/apps", s.installed)
	s.mux.HandleFunc("POST /api/devices/{id}/apps", s.install)
	s.mux.HandleFunc("DELETE /api/devices/{id}/apps/{app}", s.uninstall)
	s.mux.HandleFunc("POST /api/devices/{id}/apps/{app}/launch", s.launch)
	s.mux.HandleFunc("POST /api/devices/{id}/apps/{app}/terminate", s.terminate)
	s.mux.HandleFunc("GET /api/devices/{id}/logs", s.logs)
	s.mux.HandleFunc("GET /api/devices/{id}/crashes", s.crashes)
	s.mux.HandleFunc("GET /api/devices/{id}/settings", s.settings)
	s.mux.HandleFunc("POST /api/devices/{id}/settings", s.setSetting)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

func noStore(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		h.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, code int, v any) {
	if err, ok := v.(error); ok {
		v = map[string]string{"error": err.Error()}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func status(err error) int {
	switch {
	case errors.Is(err, device.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, device.ErrUnsupported):
		return http.StatusNotImplemented
	case errors.Is(err, errBadRequest):
		return http.StatusBadRequest
	case errors.Is(err, device.ErrBusy):
		return http.StatusConflict
	}
	return http.StatusBadGateway
}

func (s *Server) devices(w http.ResponseWriter, r *http.Request) {
	list, problems := s.hub.List(r.Context())
	reply(w, http.StatusOK, map[string]any{"devices": list, "problems": problems})
}

// with opens the request's device for the length of the request.
func (s *Server) with(w http.ResponseWriter, r *http.Request, do func(device.Session)) {
	sess, release, err := s.hub.Acquire(r.Context(), r.PathValue("id"))
	if err != nil {
		reply(w, status(err), err)
		return
	}
	defer release()
	do(sess)
}

func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: s.opts.OriginPatterns, CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	c.SetReadLimit(1 << 20)
	ctx := r.Context()
	acquire := s.hub.Acquire
	if r.URL.Query().Has("again") {
		// A stream that broke because its device was turned off mustn't turn it on as it reconnects.
		acquire = s.hub.Running
	}
	sess, release, err := acquire(ctx, r.PathValue("id"))
	if err != nil {
		b, _ := json.Marshal(map[string]string{"type": "error", "message": err.Error()})
		c.Write(ctx, websocket.MessageText, b)
		c.Close(websocket.StatusInternalError, "")
		return
	}
	defer release()
	scr := sess.Screen()
	can := features(sess)
	// A viewer sends "size" only where it is taken: a server before it answered that it wasn't input.
	can["size"] = true
	b, _ := json.Marshal(map[string]any{"type": "device", "info": sess.Info(), "screen": scr, "features": can})
	c.Write(ctx, websocket.MessageText, b)
	lim := live.Limits{Min: 500_000, Start: 2_000_000, Max: s.opts.MaxBitrate, Pixels: scr.Width * scr.Height, FPS: 60}
	// A viewer back on a link it knows starts where it last settled rather than finding it again.
	if hint, err := strconv.Atoi(r.URL.Query().Get("bitrate")); err == nil {
		lim.Start = min(lim.Max, max(lim.Min, hint))
	}
	// A viewer that says how large it draws the picture opens on one that size, not a full one it then leaves.
	lim.Drawn, _ = strconv.Atoi(r.URL.Query().Get("size"))
	err = live.Run(ctx, sess, wsConn{c}, lim, func() { s.used(sess) }, s.opts.Log.With("device", sess.Info().ID))
	if websocket.CloseStatus(err) == -1 && !errors.Is(err, context.Canceled) {
		s.opts.Log.Info("viewer left", "err", err)
	}
	c.CloseNow()
}

func (s *Server) used(sess device.Session) {
	if s.opts.OnInput != nil {
		s.opts.OnInput(sess.Info().ID)
	}
}

type wsConn struct{ c *websocket.Conn }

func (w wsConn) WriteBinary(ctx context.Context, b []byte) error {
	return w.c.Write(ctx, websocket.MessageBinary, b)
}
func (w wsConn) WriteText(ctx context.Context, b []byte) error {
	return w.c.Write(ctx, websocket.MessageText, b)
}
func (w wsConn) ReadText(ctx context.Context) ([]byte, error) {
	for {
		t, b, err := w.c.Read(ctx)
		if err != nil || t == websocket.MessageText {
			return b, err
		}
	}
}

func (s *Server) screenshot(w http.ResponseWriter, r *http.Request) {
	s.with(w, r, func(sess device.Session) {
		png, err := sess.Screenshot(r.Context())
		if err != nil {
			reply(w, status(err), err)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(png)
	})
}

// saveScreenshot writes a screenshot to ShotsDir and answers its path, for a host that attaches files by path.
func (s *Server) saveScreenshot(w http.ResponseWriter, r *http.Request) {
	if s.opts.ShotsDir == "" {
		reply(w, http.StatusNotImplemented, errors.New("screenshots aren't saved here"))
		return
	}
	s.with(w, r, func(sess device.Session) {
		png, err := sess.Screenshot(r.Context())
		if err != nil {
			reply(w, status(err), err)
			return
		}
		if err := os.MkdirAll(s.opts.ShotsDir, 0o700); err != nil {
			reply(w, http.StatusInternalServerError, err)
			return
		}
		path := filepath.Join(s.opts.ShotsDir, fmt.Sprintf("%s-%s.png", sess.Info().Name, time.Now().Format("20060102-150405.000")))
		if err := os.WriteFile(path, png, 0o600); err != nil {
			reply(w, http.StatusInternalServerError, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{"path": path})
	})
}

func (s *Server) ui(w http.ResponseWriter, r *http.Request) {
	s.with(w, r, func(sess device.Session) {
		els, err := sess.UI(r.Context())
		if err != nil {
			reply(w, status(err), err)
			return
		}
		reply(w, http.StatusOK, els)
	})
}

func (s *Server) input(w http.ResponseWriter, r *http.Request) {
	var m live.ClientMessage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&m); err != nil {
		reply(w, http.StatusBadRequest, err)
		return
	}
	s.with(w, r, func(sess device.Session) {
		s.used(sess)
		if err := live.Input(r.Context(), sess, m); err != nil {
			code := status(err)
			if errors.Is(err, live.ErrNotInput) {
				code = http.StatusBadRequest
			}
			reply(w, code, err)
			return
		}
		reply(w, http.StatusOK, map[string]bool{"ok": true})
	})
}
