package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/Busnes-app/ky-primitives/applysetup"
	"github.com/Busnes-app/ky-primitives/syncauth"
	"github.com/Busnes-app/kyrecovery-server/internal/db"
	"io"
	"log"
	"net/http"
	"strings"
)

func (s *Server) installerDirectory() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, managed, err := s.db.InstallerConfiguration(r.Context())
		if err != nil {
			directoryUnavailable(w, "setup unreadable")
			return
		}
		if !managed || b.SSO == nil {
			directoryUnavailable(w, "setup missing")
			return
		}
		// Read here, once: the middleware answers a key it cannot use like a wrong signature.
		secret, err := applysetup.Secret(b.SSO.DirectorySecretFile)
		if err != nil || len(secret) < syncauth.MinKeyBytes {
			directoryUnavailable(w, "credential unavailable")
			return
		}
		key := func(*http.Request) ([]byte, error) { return []byte(secret), nil }
		syncauth.Middleware(key, syncauth.Options{}, 64<<10, nil)(http.HandlerFunc(s.handleInstallerDirectory)).ServeHTTP(w, r)
	})
}

// directoryUnavailable answers a directory delivery this server cannot take now, for a reason of
// its own: 503, so KyIdentity sends the same one again. why is logged: fixed text, since the cause
// may name the person.
func directoryUnavailable(w http.ResponseWriter, why string) {
	log.Printf("installer directory delivery not applied: %s", why)
	w.Header().Set("Retry-After", "5")
	writeError(w, http.StatusServiceUnavailable, "Directory unavailable")
}

func (s *Server) handleInstallerDirectory(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, 400, "Directory body invalid")
		return
	}
	var user struct {
		ID     string `json:"id"`
		Active *bool  `json:"active"`
		Roles  []struct {
			Value string `json:"value"`
		} `json:"roles"`
		Meta struct {
			Version string `json:"version"`
		} `json:"meta"`
	}
	if json.Unmarshal(body, &user) != nil || user.ID == "" || len(user.ID) > 256 {
		writeError(w, 400, "Directory identity invalid")
		return
	}
	signed, _ := syncauth.EventFromContext(r)
	version := strings.TrimSuffix(strings.TrimPrefix(user.Meta.Version, `W/"`), `"`)
	if user.Meta.Version != `W/"`+version+`"` {
		writeError(w, 400, "Directory revision invalid")
		return
	}
	if (signed.Type == "user.created" || signed.Type == "user.updated") && user.Active == nil {
		writeError(w, 400, "Directory active state required")
		return
	}
	sum := sha256.Sum256(append([]byte(signed.Type+"\x00"), body...))
	s.installerMu.Lock()
	defer s.installerMu.Unlock()
	b, managed, err := s.db.InstallerConfiguration(r.Context())
	if err != nil || !managed || b.SSO == nil {
		directoryUnavailable(w, "setup unreadable")
		return
	}
	event := db.InstallerDirectory{Issuer: b.SSO.IssuerURL, Subject: user.ID, Event: signed.Type, Version: version, Digest: hex.EncodeToString(sum[:]), Active: user.Active != nil && *user.Active}
	for _, role := range user.Roles {
		event.Admin = event.Admin || role.Value == "kyrecovery.admin"
	}
	changed, err := s.db.InspectInstallerDirectory(r.Context(), event)
	if err != nil {
		switch {
		case errors.Is(err, db.ErrDirectoryRefused):
			writeError(w, 422, "Directory subject or revision refused")
		case errors.Is(err, db.ErrDirectoryState):
			directoryUnavailable(w, "retained state unreadable")
		default:
			directoryUnavailable(w, "store failed")
		}
		return
	}
	if changed {
		if err = s.ledger.ApplyInstallerDirectory(r.Context(), event); err != nil {
			directoryUnavailable(w, "store failed")
			return
		}
	}
	w.WriteHeader(204)
}
