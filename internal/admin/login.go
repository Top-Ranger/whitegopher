package admin

import (
	"crypto/subtle"
	"log/slog"
	"net/http"
	"strings"

	"github.com/Top-Ranger/whitegopher/internal/auth"
	"github.com/Top-Ranger/whitegopher/internal/obs"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

func (s *Server) loginForm(w http.ResponseWriter, r *http.Request) {
	if n, _ := s.Store.CountUsers(); n == 0 {
		http.Redirect(w, r, "/admin/setup", http.StatusSeeOther)
		return
	}
	if _, ok := s.currentSession(r); ok {
		http.Redirect(w, r, "/admin/", http.StatusSeeOther)
		return
	}
	s.render(w, r, "login", http.StatusOK, page{Title: "Sign in"})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if !s.Limiter.Allowed(ip) {
		slog.Warn("login blocked", "via", "admin", "ip", ip)
		obs.LoginsBlocked.Inc()
		w.Header().Set("Retry-After", "900")
		s.render(w, r, "login", http.StatusTooManyRequests, page{Title: "Sign in", Error: "Too many failed attempts. Try again later."})
		return
	}
	name, pass := r.PostFormValue("username"), r.PostFormValue("password")
	cu, cuErr := s.Store.UserByName(name)
	if cuErr == nil && !s.acctLimiter.Allowed(codeKey(cu.ID)) {
		slog.Warn("login blocked", "via", "admin", "user", name, "ip", ip)
		obs.LoginsBlocked.Inc()
		w.Header().Set("Retry-After", "900")
		s.render(w, r, "login", http.StatusTooManyRequests, page{Title: "Sign in", Error: "Too many failed attempts for this account. Try again later."})
		return
	}
	if cuErr == nil && cu.TOTPEnabled && !s.codeLimiter.Allowed(codeKey(cu.ID)) {
		slog.Warn("login blocked", "via", "admin", "user", name, "ip", ip)
		obs.LoginsBlocked.Inc()
		w.Header().Set("Retry-After", "900")
		s.render(w, r, "login", http.StatusTooManyRequests, page{Title: "Sign in", Error: "Too many wrong codes for this account. Try again later."})
		return
	}
	u, ok, passwordOK := s.Auth.VerifyLogin(name, pass, r.PostFormValue("code"))
	if !ok {
		s.Limiter.Fail(ip)
		if cuErr == nil && !passwordOK {
			// Wrong password for a known account: count against the
			// account, whatever address it comes from.
			s.acctLimiter.Fail(codeKey(cu.ID))
		}
		obs.LoginFailures.Inc()
		slog.Warn("login failed", "via", "admin", "user", name, "ip", ip)
		if passwordOK && r.PostFormValue("code") != "" {
			// The password was right, so the code is being guessed: count
			// against the account too, whatever address it comes from.
			s.codeLimiter.Fail(codeKey(u.ID))
		}
		s.render(w, r, "login", http.StatusUnauthorized, page{Title: "Sign in", Error: "Wrong username, password or authentication code."})
		return
	}
	s.Limiter.Reset(ip)
	if err := s.startSession(w, r, u); err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request, sess *session) {
	s.Store.DeleteSession(sess.tokenHash)
	http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/admin/", MaxAge: -1, HttpOnly: true})
	http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
}

// setup creates the first administrator when no users exist. It needs the
// setup token (from the config, the environment, or the startup log), so that
// whoever reaches the server first cannot claim the account.
func (s *Server) setupForm(w http.ResponseWriter, r *http.Request) {
	if n, _ := s.Store.CountUsers(); n > 0 {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	if s.SetupToken == "" {
		s.render(w, r, "login", http.StatusOK, page{Title: "Set up", IsSetup: true, Error: "Setup needs a token: set WHITEGOPHER_SETUP_TOKEN, or use \"whitegopher useradd\"."})
		return
	}
	s.render(w, r, "login", http.StatusOK, page{Title: "Set up", IsSetup: true})
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	redo := func(msg string) {
		s.render(w, r, "login", http.StatusUnprocessableEntity, page{Title: "Set up", IsSetup: true, Error: msg})
	}
	if n, _ := s.Store.CountUsers(); n > 0 {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	ip := s.clientIP(r)
	if !s.registerLimiter.Allowed(ip) {
		w.Header().Set("Retry-After", "3600")
		http.Error(w, "too many requests", http.StatusTooManyRequests)
		return
	}
	if s.SetupToken == "" || subtle.ConstantTimeCompare([]byte(r.PostFormValue("token")), []byte(s.SetupToken)) != 1 {
		s.registerLimiter.Fail(ip)
		slog.Warn("setup token wrong", "ip", ip)
		s.render(w, r, "login", http.StatusForbidden, page{Title: "Set up", IsSetup: true, Error: "Wrong setup token."})
		return
	}
	name, pass := strings.TrimSpace(r.PostFormValue("username")), r.PostFormValue("password")
	switch {
	case !auth.ValidUsername(name):
		redo("Username may contain letters, digits and . _ @ - (max 64).")
		return
	case len(pass) < minPasswordLen:
		redo("Password must be at least 8 characters.")
		return
	case pass != r.PostFormValue("password2"):
		redo("Passwords do not match.")
		return
	}
	hash, err := auth.HashPassword(pass)
	if err != nil {
		s.fail(w, err)
		return
	}
	id, err := s.Store.CreateUserIfNone(store.User{Username: name, PasswordHash: hash, IsAdmin: true})
	if err != nil {
		if err == store.ErrExists {
			http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
			return
		}
		s.fail(w, err)
		return
	}
	u, err := s.Store.UserByID(id)
	if err == nil {
		err = s.startSession(w, r, u)
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}
