package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadDefaultsAndFile(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:8080" || c.BasePath != "/dav" || c.LoginLimit.Window != 15*time.Minute {
		t.Fatalf("defaults wrong: %+v", c)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("listen: 127.0.0.1:9090\nlogin_limit:\n  failures: 3\n  window: 5m\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:9090" || c.LoginLimit.Failures != 3 || c.LoginLimit.Window != 5*time.Minute {
		t.Fatalf("file values not applied: %+v", c)
	}
	// Untouched keys keep their defaults.
	if c.Realm != "whitegopher" {
		t.Fatalf("default lost: %+v", c)
	}
}

func TestApplyEnv(t *testing.T) {
	t.Setenv(DSNEnv, "u:p@tcp(127.0.0.1:3306)/db")
	t.Setenv(SMTPPasswordEnv, "secret")
	t.Setenv(SetupTokenEnv, "abcde-fghij-klmno-pqrst-uvwxy")
	t.Setenv(BaseURLEnv, "https://cal.example.com")
	c := Default()
	c.ApplyEnv()
	if c.DB.DSN != "u:p@tcp(127.0.0.1:3306)/db" || c.SMTP.Password != "secret" || c.Admin.SetupToken != "abcde-fghij-klmno-pqrst-uvwxy" || c.Admin.BaseURL != "https://cal.example.com" {
		t.Fatalf("env not applied: %+v", c)
	}
}

func TestValidate(t *testing.T) {
	c := Default()
	c.DB.DSN = "u:p@tcp(127.0.0.1:3306)/db"
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.DB.Driver = "sqlite"
	if err := c.Validate(); err == nil {
		t.Error("bad driver accepted")
	}
	c = Default()
	c.DB.DSN = "u:p@tcp(127.0.0.1:3306)/db"
	c.SMTP.Host = "mail.example.com"
	if err := c.Validate(); err == nil {
		t.Error("smtp without from accepted")
	}
	c = Default()
	c.DB.DSN = "u:p@tcp(127.0.0.1:3306)/db"
	c.Proxy.Trusted = []string{"not-an-ip"}
	if err := c.Validate(); err == nil {
		t.Error("bad proxy.trusted accepted")
	}
	c = Default()
	c.DB.DSN = "u:p@tcp(127.0.0.1:3306)/db"
	c.Admin.Invites = "sometimes"
	if err := c.Validate(); err == nil {
		t.Error("bad admin.invites accepted")
	}
	c = Default()
	c.DB.DSN = "u:p@tcp(127.0.0.1:3306)/db"
	c.Admin.BaseURL = "cal.example.com"
	if err := c.Validate(); err == nil {
		t.Error("base_url without scheme accepted")
	}
}

func TestTrustedProxies(t *testing.T) {
	c := Default()
	c.Proxy.Trusted = []string{"127.0.0.1", "10.0.0.0/8", "::1"}
	ps, err := c.TrustedProxies()
	if err != nil || len(ps) != 3 {
		t.Fatalf("got %v, %v", ps, err)
	}
	c.Proxy.Trusted = []string{"bogus"}
	if _, err := c.TrustedProxies(); err == nil {
		t.Fatal("bogus entry accepted")
	}
}
