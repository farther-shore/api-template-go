package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(map[string]string{"FS_SECRET_KEY": "fsrt_test_x"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != "3000" || cfg.LogLevel != slog.LevelInfo || cfg.ShutdownTimeout != 20*time.Second || cfg.FartherShoreURL != "" {
		t.Errorf("defaults = %+v", cfg)
	}
}

func TestLoadReadsEveryVariable(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"FS_SECRET_KEY": "fsrt_live_x", "PORT": "8080", "FS_CORE_URL": "https://example.test",
		"LOG_LEVEL": "debug", "SHUTDOWN_TIMEOUT": "5s",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != "8080" || cfg.FartherShoreURL != "https://example.test" ||
		cfg.LogLevel != slog.LevelDebug || cfg.ShutdownTimeout != 5*time.Second {
		t.Errorf("config = %+v", cfg)
	}
}

func TestLoadReportsEveryProblemAtOnce(t *testing.T) {
	_, err := Load(env(map[string]string{"PORT": "http", "LOG_LEVEL": "loud", "SHUTDOWN_TIMEOUT": "-1s"}))
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{"PORT", "FS_SECRET_KEY", "LOG_LEVEL", "SHUTDOWN_TIMEOUT"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %s: %v", want, err)
		}
	}
	if _, err := Load(env(map[string]string{"FS_SECRET_KEY": "sk_live_wrong"})); err == nil {
		t.Error("a key with the wrong prefix was accepted")
	}
}
