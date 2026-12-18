package admin

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/Top-Ranger/whitegopher/internal/exporter"
)

type exportWriter struct {
	http.ResponseWriter
	wrote bool
}

func (w *exportWriter) Write(p []byte) (int, error) {
	w.wrote = true
	return w.ResponseWriter.Write(p)
}

// exportData serves the signed-in user's data as a ZIP download (GDPR export,
// see docs/data-format.md).
func (s *Server) exportData(w http.ResponseWriter, r *http.Request, sess *session) {
	name := sanitizeFilename(sess.User.Username) + "-export.zip"
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	ew := &exportWriter{ResponseWriter: w}
	// GDPR export: secrets stay blinded; the CLI-only -with-secrets switch
	// is what writes real credentials for server-to-server transfers.
	if _, err := exporter.Export(s.Store, sess.User.ID, ew, exporter.Options{}); err != nil {
		slog.Error("admin export", "user", sess.User.Username, "err", err)
		if !ew.wrote {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Del("Content-Disposition")
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
	}
}

func sanitizeFilename(name string) string {
	return strings.Map(func(r rune) rune {
		if r == '"' || r == '\\' || r < 0x20 || r == 0x7f {
			return '_'
		}
		return r
	}, name)
}
