package server

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/mingo023/zoes-device/device"
)

// maxApp is the largest app taken over HTTP.
const maxApp = 4 << 30

func (s *Server) withInstaller(w http.ResponseWriter, r *http.Request, do func(device.Session, device.Installer)) {
	s.with(w, r, func(sess device.Session) {
		in, ok := sess.(device.Installer)
		if !ok {
			reply(w, http.StatusNotImplemented, device.ErrUnsupported)
			return
		}
		do(sess, in)
	})
}

func (s *Server) installed(w http.ResponseWriter, r *http.Request) {
	s.withInstaller(w, r, func(_ device.Session, in device.Installer) {
		apps, err := in.Installed(r.Context())
		if err != nil {
			reply(w, status(err), err)
			return
		}
		reply(w, http.StatusOK, apps)
	})
}

// onApp answers a request that does something to one app.
func (s *Server) onApp(w http.ResponseWriter, r *http.Request, do func(device.Installer, string) error) {
	s.withInstaller(w, r, func(sess device.Session, in device.Installer) {
		s.used(sess)
		if err := do(in, r.PathValue("app")); err != nil {
			reply(w, status(err), err)
			return
		}
		reply(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

func (s *Server) launch(w http.ResponseWriter, r *http.Request) {
	s.onApp(w, r, func(in device.Installer, app string) error { return in.Launch(r.Context(), app) })
}

func (s *Server) terminate(w http.ResponseWriter, r *http.Request) {
	s.onApp(w, r, func(in device.Installer, app string) error { return in.Terminate(r.Context(), app) })
}

func (s *Server) uninstall(w http.ResponseWriter, r *http.Request) {
	s.onApp(w, r, func(in device.Installer, app string) error { return in.Uninstall(r.Context(), app) })
}

// install takes the app in the request's body, named by name: an .apk as it is, or a .app, which is a folder, in a tar.
func (s *Server) install(w http.ResponseWriter, r *http.Request) {
	s.withInstaller(w, r, func(sess device.Session, in device.Installer) {
		dir, err := os.MkdirTemp("", "zoes-app-")
		if err != nil {
			reply(w, http.StatusInternalServerError, err)
			return
		}
		defer os.RemoveAll(dir)
		path, err := unpack(dir, r.URL.Query().Get("name"), http.MaxBytesReader(w, r.Body, maxApp))
		if err != nil {
			reply(w, status(err), err)
			return
		}
		s.used(sess)
		id, err := in.Install(r.Context(), path)
		if err != nil {
			reply(w, status(err), err)
			return
		}
		reply(w, http.StatusOK, map[string]string{"id": id})
	})
}

// unpack writes the app called name into dir, and says where.
func unpack(dir, name string, body io.Reader) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if name != filepath.Base(name) || strings.ContainsAny(name, `/\`) {
		return "", fmt.Errorf("%w: %q names no app", errBadRequest, name)
	}
	path := filepath.Join(dir, name)
	switch strings.ToLower(filepath.Ext(name)) {
	case ".apk":
		return path, write(root, name, body, 0o600)
	case ".app":
		return path, untar(root, name, body)
	}
	return "", fmt.Errorf("%w: only an .apk or a .app can be installed", errBadRequest)
}

func write(root *os.Root, name string, from io.Reader, mode os.FileMode) error {
	f, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, from)
	return errors.Join(err, f.Close())
}

// untar writes the folder called name out of a tar. The root keeps every path in it, through links too.
func untar(root *os.Root, name string, body io.Reader) error {
	in := tar.NewReader(body)
	for {
		h, err := in.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("%w: %v", errBadRequest, err)
		}
		at := filepath.Clean(filepath.FromSlash(h.Name))
		if at != name && !strings.HasPrefix(at, name+string(filepath.Separator)) {
			continue
		}
		if err := root.MkdirAll(filepath.Dir(at), 0o700); err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			err = root.MkdirAll(at, 0o700)
		case tar.TypeReg:
			err = write(root, at, in, 0o600|os.FileMode(h.Mode)&0o100)
		case tar.TypeSymlink:
			err = root.Symlink(h.Linkname, at)
		}
		if err != nil {
			return err
		}
	}
	if _, err := root.Stat(name); err != nil {
		return fmt.Errorf("%w: no %s in what was sent", errBadRequest, name)
	}
	return nil
}
