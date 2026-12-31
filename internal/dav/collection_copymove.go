package dav

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/Top-Ranger/whitegopher/internal/sched"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

func (s *Server) copyMoveFlatCollection(w http.ResponseWriter, r *http.Request, u store.User, t target) {
	src, ok := s.lookupCollection(w, r, u, t)
	if !ok {
		return
	}
	if src.Special != "" || src.Access != "" || src.OwnerID != u.ID {
		http.Error(w, "only ordinary owned collections can be copied or moved", http.StatusForbidden)
		return
	}
	depth := strings.TrimSpace(r.Header.Get("Depth"))
	if depth == "" {
		depth = "infinity"
	}
	if r.Method == "MOVE" && depth != "infinity" || r.Method == "COPY" && depth != "infinity" && depth != "0" {
		http.Error(w, "bad Depth header", http.StatusBadRequest)
		return
	}
	overwrite := true
	if value := strings.TrimSpace(r.Header.Get("Overwrite")); value != "" {
		if value != "T" && value != "F" {
			http.Error(w, "bad Overwrite header", http.StatusBadRequest)
			return
		}
		overwrite = value == "T"
	}

	destinationHeader := strings.TrimSpace(r.Header.Get("Destination"))
	if destinationHeader == "" {
		http.Error(w, "missing Destination header", http.StatusBadRequest)
		return
	}
	destinationURL, err := url.Parse(destinationHeader)
	if err != nil || destinationURL.Path == "" || destinationURL.RawQuery != "" || destinationURL.Fragment != "" || destinationURL.Scheme != "" && destinationURL.Host == "" {
		http.Error(w, "bad Destination header", http.StatusBadRequest)
		return
	}
	if destinationURL.Host != "" && !strings.EqualFold(destinationURL.Host, r.Host) {
		http.Error(w, "Destination on another origin", http.StatusBadRequest)
		return
	}
	rel := strings.Trim(strings.TrimPrefix(destinationURL.Path, s.BasePath), "/")
	parts := strings.Split(rel, "/")
	if len(parts) != 3 || parts[0] == "" {
		http.Error(w, "Destination must name a flat collection", http.StatusBadRequest)
		return
	}
	dt := target{n: 3, area: parts[0], user: parts[1], slug: parts[2]}
	if dt.area != t.area || dt.user != u.Username {
		http.Error(w, "Destination outside this user's tree", http.StatusForbidden)
		return
	}
	if !ValidSlug(dt.slug) {
		http.Error(w, "invalid destination collection name", http.StatusForbidden)
		return
	}
	if dt.slug == t.slug {
		http.Error(w, "source and destination are the same", http.StatusForbidden)
		return
	}

	destination, err := s.Store.GetCollection(u.ID, src.Kind, dt.slug)
	destinationExists := err == nil
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.fail(w, r, err)
		return
	}
	if destinationExists && destination.Special != "" {
		http.Error(w, "special collections cannot be overwritten", http.StatusForbidden)
		return
	}
	if !destinationExists {
		taken, err := s.Store.SlugTaken(u.ID, src.Kind, dt.slug)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if taken {
			http.Error(w, "destination collection name is already in use", http.StatusForbidden)
			return
		}
	}
	if destinationExists && !overwrite {
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}

	var ifScheduleTag func(string) bool
	if header := r.Header.Get("If-Schedule-Tag-Match"); header != "" {
		ifScheduleTag = etagMatcher(header)
	}
	created, err := s.Store.CopyMoveCollection(src, store.CollectionCopyMoveOptions{
		DestinationSlug: dt.slug,
		Move:            r.Method == "MOVE",
		Depth:           depth,
		Overwrite:       overwrite,
		QuotaBytes:      s.quotaFor(u),
		IfScheduleTag:   ifScheduleTag,
		NewScheduleTag:  sched.NewScheduleTag,
	})
	switch {
	case errors.Is(err, store.ErrPrecondition):
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	case errors.Is(err, store.ErrQuota):
		writeError(w, http.StatusInsufficientStorage, "<D:quota-not-exceeded/>")
		return
	case errors.Is(err, store.ErrInvalidCollection):
		http.Error(w, "invalid collection copy/move", http.StatusForbidden)
		return
	case errors.Is(err, store.ErrNotFound):
		http.NotFound(w, r)
		return
	case errors.Is(err, store.ErrExists):
		http.Error(w, "destination collection name is already in use", http.StatusConflict)
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	if created {
		w.WriteHeader(http.StatusCreated)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
