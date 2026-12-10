package storetest

import (
	"os"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
)

func TestConstants(t *testing.T) {
	if DSNEnv != "WHITEGOPHER_TEST_MYSQL_DSN" {
		t.Fatalf("DSNEnv = %q, want WHITEGOPHER_TEST_MYSQL_DSN", DSNEnv)
	}
	if SkipEnv != "WHITEGOPHER_TEST_SKIP_DB" {
		t.Fatalf("SkipEnv = %q, want WHITEGOPHER_TEST_SKIP_DB", SkipEnv)
	}
}

func TestDSNSkipWhenNoEnv(t *testing.T) {
	// When DSNEnv is unset and SkipEnv=1, DSN calls t.Skipf, skipping the test.
	os.Unsetenv(DSNEnv)
	t.Setenv(SkipEnv, "1")
	DSN(t) // should skip this test via t.Skipf
	t.Fatal("DSN should have skipped, not reached here")
}

func TestDSNEnvParsing(t *testing.T) {
	// Verify that a valid base DSN gets its DBName cleared properly.
	cfg, err := mysql.ParseDSN("root@tcp(127.0.0.1:3306)/originaldb")
	if err != nil {
		t.Fatal(err)
	}
	cfg.DBName = ""
	if cfg.DBName != "" {
		t.Fatal("DBName not cleared")
	}
	dsn := cfg.FormatDSN()
	if strings.Contains(dsn, "originaldb") {
		t.Fatalf("original db name still in DSN: %s", dsn)
	}
}

func TestDSNEnvParsingWithParams(t *testing.T) {
	// A DSN with parameters should preserve them after clearing DBName.
	cfg, err := mysql.ParseDSN("user:pass@tcp(10.0.0.1:3307)/mydb?charset=utf8mb4&parseTime=true")
	if err != nil {
		t.Fatal(err)
	}
	cfg.DBName = ""
	dsn := cfg.FormatDSN()
	if strings.Contains(dsn, "mydb") {
		t.Fatalf("db name not cleared: %s", dsn)
	}
	if !strings.Contains(dsn, "charset=utf8mb4") {
		t.Fatalf("params lost: %s", dsn)
	}
	if !strings.Contains(dsn, "parseTime=true") {
		t.Fatalf("params lost: %s", dsn)
	}
}

func TestNewWithSkipEnv(t *testing.T) {
	// With SkipEnv=1 and no DSNEnv, New should skip.
	os.Unsetenv(DSNEnv)
	t.Setenv(SkipEnv, "1")
	New(t) // should skip
	t.Fatal("New should have skipped, not reached here")
}
