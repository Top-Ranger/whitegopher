package dav

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/Top-Ranger/whitegopher/internal/store"
)

// ifSyncCond is one tagged list of an If header: the resource tag and the
// sync tokens carried in its parenthesized list.
type ifSyncCond struct {
	tag    string
	tokens []string
}

// parseIfSyncConds extracts resource tags and the sync tokens inside their
// lists from an If header (RFC 4918 10.4 grammar; RFC 6578 5 carries
// sync-tokens as coded URLs in those lists). Untagged lists and ordinary
// entity tags are ignored.
func parseIfSyncConds(h string) []ifSyncCond {
	var conds []ifSyncCond
	inList := false
	for i := 0; i < len(h); {
		switch h[i] {
		case '<':
			j := strings.IndexByte(h[i+1:], '>')
			if j < 0 {
				return conds
			}
			val := h[i+1 : i+1+j]
			i += j + 2
			if inList {
				if len(conds) > 0 && strings.HasPrefix(val, "urn:whitegopher:sync:") {
					conds[len(conds)-1].tokens = append(conds[len(conds)-1].tokens, val)
				}
			} else {
				conds = append(conds, ifSyncCond{tag: val})
			}
		case '(':
			inList = true
			i++
		case ')':
			inList = false
			i++
		default:
			i++
		}
	}
	return conds
}

// resolveIfTag maps an If-header resource tag to one of the user's
// collections. Tags that are not absolute paths of a collection the user
// can access do not resolve.
func (s *Server) resolveIfTag(tag string, u store.User) (store.Collection, bool) {
	pu, err := url.Parse(strings.TrimSpace(tag))
	if err != nil {
		return store.Collection{}, false
	}
	rel := strings.Trim(strings.TrimPrefix(pu.Path, s.BasePath), "/")
	parts := strings.Split(rel, "/")
	if len(parts) != 3 || parts[1] != u.Username {
		return store.Collection{}, false
	}
	var kind string
	switch parts[0] {
	case "calendars":
		kind = store.KindCalendar
	case "addressbooks":
		kind = store.KindAddressBook
	default:
		return store.Collection{}, false
	}
	c, err := s.Store.ResolveCollection(u.ID, kind, parts[2])
	if err != nil {
		return store.Collection{}, false
	}
	return c, true
}

// ifSyncTokenStale evaluates the sync-token conditions RFC 6578 5 allows
// in an If header: a resource tag naming one of the user's collections
// carries sync tokens that must include that collection's current token.
// As in RFC 4918 10.4.4, a list is satisfied when any of its tokens
// matches, and the header is satisfied when any resolvable list is.
func (s *Server) ifSyncTokenStale(r *http.Request, u store.User) bool {
	h := r.Header.Get("If")
	if !strings.Contains(h, "urn:whitegopher:sync:") {
		return false
	}
	resolvable := false
	for _, cond := range parseIfSyncConds(h) {
		if len(cond.tokens) == 0 {
			continue
		}
		c, ok := s.resolveIfTag(cond.tag, u)
		if !ok {
			continue
		}
		resolvable = true
		seq, err := s.Store.SyncSeq(c.ID)
		if err != nil {
			continue
		}
		current := syncToken(c.ID, seq)
		for _, tok := range cond.tokens {
			if tok == current {
				return false // one satisfied list satisfies the header
			}
		}
	}
	return resolvable
}
