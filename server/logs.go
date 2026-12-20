package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/mingo023/zoes-device/device"
)

const (
	// logBack is how far back a page's log starts.
	logBack = 5 * time.Minute
	// logBeat is how often lines are sent, at most maxLines of them: more than anyone reads.
	logBeat  = 200 * time.Millisecond
	maxLines = 400
)

// logged is an event of the log. Dropped is how many lines came too fast to send.
type logged struct {
	Lines   []device.Line `json:"lines,omitempty"`
	Dropped int           `json:"dropped,omitempty"`
	Error   string        `json:"error,omitempty"`
}

func (s *Server) withLogs(w http.ResponseWriter, r *http.Request, do func(device.Logs)) {
	s.with(w, r, func(sess device.Session) {
		l, ok := sess.(device.Logs)
		if !ok {
			reply(w, http.StatusNotImplemented, device.ErrUnsupported)
			return
		}
		do(l)
	})
}

func (s *Server) crashes(w http.ResponseWriter, r *http.Request) {
	s.withLogs(w, r, func(l device.Logs) {
		all, err := l.Crashes(r.Context())
		if err != nil {
			reply(w, status(err), err)
			return
		}
		reply(w, http.StatusOK, all)
	})
}

// logs streams app's log, or the whole device's, as server-sent events: the last minutes', then each line as it is
// written. level is the least to send and q what a line must say.
func (s *Server) logs(w http.ResponseWriter, r *http.Request) {
	s.withLogs(w, r, func(l device.Logs) {
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		ask := r.URL.Query()
		wanted := device.Wanted(ask.Get("level"), ask.Get("q"))
		lines, ended := make(chan device.Line, 1024), make(chan error, 1)
		go func() {
			ended <- l.Logs(ctx, device.LogAsk{App: ask.Get("app"), Since: time.Now().Add(-logBack), Follow: true}, func(l device.Line) {
				if !wanted(l) {
					return
				}
				select {
				case lines <- l:
				case <-ctx.Done():
				}
			})
		}()
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		out := http.NewResponseController(w)
		tell := func(b []byte) bool {
			_, err := w.Write(b)
			return err == nil && out.Flush() == nil
		}
		send := func(v logged) bool {
			b, _ := json.Marshal(v)
			return tell(slices.Concat([]byte("data: "), b, []byte("\n\n")))
		}
		if !tell([]byte(":\n\n")) {
			return
		}
		var batch logged
		flush := func() bool {
			if len(batch.Lines) == 0 {
				return true
			}
			sent := send(batch)
			batch = logged{}
			return sent
		}
		add := func(l device.Line) {
			if len(batch.Lines) == maxLines {
				batch.Lines = batch.Lines[1:]
				batch.Dropped++
			}
			batch.Lines = append(batch.Lines, l)
		}
		beat := time.NewTicker(logBeat)
		defer beat.Stop()
		for {
			select {
			case l := <-lines:
				add(l)
			case <-beat.C:
				if !flush() {
					return
				}
			case err := <-ended:
				for len(lines) > 0 {
					add(<-lines)
				}
				if flush() && ctx.Err() == nil {
					send(logged{Error: strings.TrimSpace(cmp.Or(err, errors.New("the device's log ended")).Error())})
				}
				return
			}
		}
	})
}
