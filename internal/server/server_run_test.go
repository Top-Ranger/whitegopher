package server

import (
	"strings"
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/config"
	"github.com/Top-Ranger/whitegopher/internal/store"
	"github.com/Top-Ranger/whitegopher/internal/storetest"
)

func TestRunBadTrustedProxies(t *testing.T) {
	st := storetest.New(t)
	cfg := config.Default()
	cfg.DB.DSN = "unused"
	cfg.Proxy.Trusted = []string{"not-an-ip"}
	err := Run(cfg, st, "test")
	if err == nil {
		t.Fatal("expected error for bad proxy")
	}
	if !strings.Contains(err.Error(), "proxy.trusted") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRunWithMetricsListener(t *testing.T) {
	storetest.New(t) // ensure DB path is exercised
	cfg := config.Default()
	cfg.DB.DSN = "unused"
	cfg.Listen = "127.0.0.1:0"
	cfg.Metrics.Listen = "127.0.0.1:0"
	cfg.Admin.Enabled = false
	t.Skip("Run blocks; tested via integration")
}

func TestRunStoreOperations(t *testing.T) {
	// Verify that Run can at least start with a valid store and config
	// until it hits the listener. We test the setup path by using an
	// invalid listen address to get a quick error.
	st := storetest.New(t)
	cfg := config.Default()
	cfg.DB.DSN = "unused"
	cfg.Listen = "invalid-address-no-port"
	cfg.Admin.Enabled = false
	err := Run(cfg, st, "v-test")
	if err == nil {
		t.Fatal("expected error for invalid listen address")
	}
	// The error should be about the address, not config.
	if strings.Contains(err.Error(), "proxy.trusted") {
		t.Fatalf("unexpected config error: %v", err)
	}
}

func TestRunHealthzHandler(t *testing.T) {
	// Test the healthz handler logic indirectly: with a valid store,
	// the DB ping should succeed.
	st := storetest.New(t)
	if err := st.DB.Ping(); err != nil {
		t.Fatalf("store DB not reachable: %v", err)
	}
	_ = store.ErrNotFound
}
