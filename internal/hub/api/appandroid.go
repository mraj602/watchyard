package api

import (
	"encoding/json"
	"net/http"
	"os"
	"time"

	"github.com/mraj602/watchyard/internal/hub/appmirror"
	"github.com/mraj602/watchyard/internal/hub/auth"
)

// AppMirror is the hub's mirror of the newest Android release (internal/hub/appmirror, phone.md
// P16.2). Nil: both routes answer 404 "nothing mirrored".
type AppMirror interface {
	Current() (appmirror.Release, bool)
}

func init() {
	Register("GET", "/v1/app/android", func(s *Server) http.Handler { return http.HandlerFunc(s.androidRelease) })
	Register("GET", "/v1/app/android/apk", func(s *Server) http.Handler { return http.HandlerFunc(s.androidAPK) })
}

func (s *Server) mirrored() (appmirror.Release, bool) {
	if s.cfg.AppMirror == nil {
		return appmirror.Release{}, false
	}
	return s.cfg.AppMirror.Current()
}

// androidRelease serves the manifest as released, plus the hub's download urls: `url` for the
// universal APK and one in each entry of `abis` whose file is mirrored (others are dropped).
func (s *Server) androidRelease(w http.ResponseWriter, r *http.Request) {
	rel, ok := s.mirrored()
	if !ok {
		auth.WriteError(w, http.StatusNotFound, "not_found", "no app release is mirrored")
		return
	}
	var m map[string]any
	if json.Unmarshal(rel.Raw, &m) != nil {
		auth.WriteError(w, http.StatusNotFound, "not_found", "no app release is mirrored")
		return
	}
	m["url"] = "/v1/app/android/apk"
	if abis, ok := m["abis"].(map[string]any); ok {
		for abi, v := range abis {
			e, isObj := v.(map[string]any)
			if !isObj || rel.ABIPaths[abi] == "" {
				delete(abis, abi)
				continue
			}
			e["url"] = "/v1/app/android/apk?abi=" + abi
		}
	}
	writeJSON(w, http.StatusOK, m)
}

// androidAPK streams an APK unchanged (Range works through ServeContent): the universal one,
// or with ?abi= that CPU type's.
func (s *Server) androidAPK(w http.ResponseWriter, r *http.Request) {
	rel, ok := s.mirrored()
	if !ok {
		auth.WriteError(w, http.StatusNotFound, "not_found", "no app release is mirrored")
		return
	}
	path, name, sha := rel.APKPath, rel.Manifest.APK, rel.Manifest.SHA256
	if abi := r.URL.Query().Get("abi"); abi != "" {
		if path = rel.ABIPaths[abi]; path == "" {
			auth.WriteError(w, http.StatusNotFound, "not_found", "no app release is mirrored for this CPU type")
			return
		}
		name, sha = rel.Manifest.ABIs[abi].APK, rel.Manifest.ABIs[abi].SHA256
	}
	f, err := os.Open(path)
	if err != nil {
		auth.WriteError(w, http.StatusNotFound, "not_found", "no app release is mirrored")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	w.Header().Set("ETag", `"`+sha+`"`)
	http.ServeContent(w, r, name, time.Time{}, f)
}
