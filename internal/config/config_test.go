package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestDefaultIsValidLite(t *testing.T) {
	c, err := Load("", envOf(nil))
	if err != nil || c.Mode != "lite" || c.Database.Driver != "sqlite" || c.Redis.Enabled {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestYAMLThenEnvOverride(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.yaml")
	os.WriteFile(p, []byte("mode: full\ndatabase:\n  driver: mysql\n  dsn: u:p@tcp(db:3306)/re\nredis:\n  enabled: true\n  addr: redis:6379\nengine:\n  maxRewardsPerTxn: 2\n"), 0o600)
	c, err := Load(p, envOf(map[string]string{"RE_DB_DRIVER": "MSSQL", "RE_DB_DSN": "sqlserver://sa:secret@db:1433?database=re", "RE_ADMIN_KEYS": "a1, a2 ,", "RE_SECURITY_ENABLED": "true"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Database.Driver != "sqlserver" || c.Engine.MaxRewardsPerTxn != 2 || len(c.Security.AdminKeys) != 2 || c.Security.AdminKeys[1] != "a2" {
		t.Fatalf("%+v", c)
	}
	r := c.Redacted()
	if strings.Contains(r.Database.DSN, "secret") || r.Security.AdminKeys[0] != "***" || c.Security.AdminKeys[0] != "a1" {
		t.Fatalf("redaction %+v", r)
	}
}

func TestLiteForcesRedisOff(t *testing.T) {
	c, err := Load("", envOf(map[string]string{"RE_REDIS_ENABLED": "true"}))
	if err != nil || c.Redis.Enabled {
		t.Fatalf("%v %v", c.Redis, err)
	}
}

func TestInvalidSettings(t *testing.T) {
	cases := map[string]map[string]string{
		"bad mode":           {"RE_MODE": "turbo"},
		"bad driver":         {"RE_DB_DRIVER": "oracle"},
		"full with sqlite":   {"RE_MODE": "full", "RE_REDIS_ENABLED": "true"},
		"full without redis": {"RE_MODE": "full", "RE_DB_DRIVER": "mysql"},
		"security no keys":   {"RE_SECURITY_ENABLED": "true"},
		"bad timezone":       {"RE_TIMEZONE": "Mars/Base"},
		"bad bool":           {"RE_SEED_DEMO": "maybe"},
		"bad int":            {"RE_DB_MAX_OPEN": "lots"},
	}
	for name, env := range cases {
		if _, err := Load("", envOf(env)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if _, err := Load("/no/such/file.yaml", envOf(nil)); err == nil {
		t.Error("missing file should fail")
	}
	p := filepath.Join(t.TempDir(), "bad.yaml")
	os.WriteFile(p, []byte("mode: [oops"), 0o600)
	if _, err := Load(p, envOf(nil)); err == nil {
		t.Error("bad yaml should fail")
	}
}

func TestRedactDSN(t *testing.T) {
	for in, want := range map[string]string{
		"reward:pw@tcp(h:3306)/db":                    "reward:***@tcp(h:3306)/db",
		"sqlserver://sa:pw@h:1433?database=re":        "sqlserver://sa:***@h:1433?database=re",
		"server=h;user id=sa;password=pw;database=re": "server=h;user id=sa;password=***;database=re",
		"reward-engine.db":                            "reward-engine.db",
	} {
		if got := redactDSN(in); got != want {
			t.Errorf("%s -> %s want %s", in, got, want)
		}
	}
}
