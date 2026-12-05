package admin

import (
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Top-Ranger/whitegopher/internal/exporter"
)

// exportData serves the signed-in user's data as a ZIP download (GDPR export,
// see docs/data-format.md).
func (s *Server) exportData(w http.ResponseWriter, r *http.Request, sess *session) {
	f, err := os.CreateTemp("", "whitegopher-export-*.zip")
	if err != nil {
		s.fail(w, err)
		return
	}
	defer os.Remove(f.Name())
	defer f.Close()
	// GDPR export: secrets stay blinded; the CLI-only -with-secrets switch
	// is what writes real credentials for server-to-server transfers.
	if _, err := exporter.Export(s.Store, sess.User.ID, f, exporter.Options{}); err != nil {
		s.fail(w, err)
		return
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		s.fail(w, err)
		return
	}
	name := sanitizeFilename(sess.User.Username) + "-export.zip"
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeContent(w, r, name, time.Now(), f)
}

func sanitizeFilename(name string) string {
	return strings.Map(func(r rune) rune {
		if r == '"' || r == '\\' || r < 0x20 || r == 0x7f {
			return '_'
		}
		return r
	}, name)
}
