package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	libconfig "github.com/standards-lab/go-core/config"

	"github.com/JaimeStill/capstone-bunrei/internal/config"
	"github.com/JaimeStill/capstone-bunrei/internal/config/configtest"
)

const required = `"database": {"name": "app"}, "storage": {"container": "bunrei"}, ` +
	`"nats": {"stream": "BUNREI_JOBS", "prefix": "bunrei.job"}, ` +
	`"nats_queue": {"stream": "BUNREI_WORK", "subject": "bunrei.work", "dead_letter": "bunrei.work.dead"}, ` +
	`"messaging": {"source": "bunrei"}, "jobs": {"work_dir": "work"}, "docproc": ` + configtest.DocprocSettings

func inDir(t *testing.T, files map[string]string) {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	t.Chdir(dir)
	t.Setenv("BUNREI_ENV", "")
	t.Setenv("BUNREI_SHUTDOWN_TIMEOUT", "")
}

func loadDevelopment(t *testing.T) (*config.Config, error) {
	t.Helper()
	t.Setenv("BUNREI_ENV", "local")
	return libconfig.Load[config.Config](libconfig.Options{Dir: "../../..", SecretsName: "secrets.example.json", EnvVar: "BUNREI_ENV"})
}

func TestLoad_ShutdownTimeoutIsTopLevelKey(t *testing.T) {
	inDir(t, map[string]string{"config.json": `{"shutdown_timeout": "3s", ` + required + `}`})

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.ShutdownTimeout.Duration(); got != 3*time.Second {
		t.Errorf("ShutdownTimeout = %s, want 3s from the file", got)
	}
}

func TestLoad_ShutdownTimeoutDefaultsTo10s(t *testing.T) {
	inDir(t, map[string]string{"config.json": `{` + required + `}`})

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.ShutdownTimeout.Duration(); got != 10*time.Second {
		t.Errorf("ShutdownTimeout = %s, want the 10s default", got)
	}
}

func TestLoad_EnvOverridesFileShutdownTimeout(t *testing.T) {
	inDir(t, map[string]string{"config.json": `{"shutdown_timeout": "3s", ` + required + `}`})
	t.Setenv("BUNREI_SHUTDOWN_TIMEOUT", "4s")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.ShutdownTimeout.Duration(); got != 4*time.Second {
		t.Errorf("ShutdownTimeout = %s, want 4s from BUNREI_SHUTDOWN_TIMEOUT", got)
	}
}

func TestLoad_OverlayShutdownTimeout(t *testing.T) {
	cases := map[string]struct {
		overlay string
		want    time.Duration
	}{
		"overlay sets it":   {`{"shutdown_timeout": "7s"}`, 7 * time.Second},
		"overlay leaves it": {`{"log": {"level": "debug"}}`, 3 * time.Second},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			inDir(t, map[string]string{
				"config.json":      `{"shutdown_timeout": "3s", ` + required + `}`,
				"config.test.json": tc.overlay,
			})
			t.Setenv("BUNREI_ENV", "test")

			cfg, err := config.Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := cfg.ShutdownTimeout.Duration(); got != tc.want {
				t.Errorf("ShutdownTimeout = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestLoad_RejectsUnknownTopLevelKeys(t *testing.T) {
	for _, key := range []string{"Config", "Env"} {
		t.Run(key, func(t *testing.T) {
			inDir(t, map[string]string{"config.json": `{"` + key + `": {}}`})

			_, err := config.Load()
			if err == nil {
				t.Fatalf("Load accepted a %q key", key)
			}
			if want := `unknown field "` + key + `"`; !strings.Contains(err.Error(), want) {
				t.Errorf("error = %v, want %s", err, want)
			}
		})
	}
}
