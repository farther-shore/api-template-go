package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	backend "github.com/farther-shore/backend-go"
)

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(map[string]string{EnvSecretKey: "fsrt_test_x"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Host != "" || cfg.Port != "3000" || cfg.LogLevel != slog.LevelInfo || cfg.ShutdownTimeout != 20*time.Second || cfg.FartherShoreURL != "" ||
		cfg.Backend != "" || cfg.Environment != nil {
		t.Errorf("defaults = %+v", cfg)
	}
}

func TestLoadReadsEveryVariable(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		EnvSecretKey: "fsrt_live_x", EnvPort: "8080", EnvFartherShoreURL: "https://example.test",
		EnvLogLevel: "debug", EnvShutdownTimeout: "5", EnvHostname: "replica-1", EnvHost: "127.0.0.1",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Host != "127.0.0.1" || cfg.Port != "8080" || cfg.FartherShoreURL != "https://example.test" ||
		cfg.LogLevel != slog.LevelDebug || cfg.ShutdownTimeout != 5*time.Second || cfg.InstanceID != "replica-1" {
		t.Errorf("config = %+v", cfg)
	}
}

func TestLoadAcceptsEveryPort(t *testing.T) {
	// 0 asks for any free port; the port bound is in the "listening" log line.
	for _, port := range []string{"0", "1", "65535"} {
		if _, err := Load(env(map[string]string{EnvSecretKey: "fsrt_test_x", EnvPort: port})); err != nil {
			t.Errorf("PORT %s: %v", port, err)
		}
	}
	for _, port := range []string{"-1", "65536", "70000", "3000.5", "http"} {
		_, err := Load(env(map[string]string{EnvSecretKey: "fsrt_test_x", EnvPort: port}))
		if err == nil || !strings.Contains(err.Error(), EnvPort) {
			t.Errorf("PORT %s: err = %v, want one that names %s", port, err, EnvPort)
		}
	}
}

func TestLoadTakesTheShutdownTimeoutInWholeSeconds(t *testing.T) {
	for _, raw := range []string{"0", "-1", "1.5", "20s", "soon"} {
		_, err := Load(env(map[string]string{EnvSecretKey: "fsrt_test_x", EnvShutdownTimeout: raw}))
		if err == nil || !strings.Contains(err.Error(), EnvShutdownTimeout) {
			t.Errorf("%s %s: err = %v, want one that names the variable", EnvShutdownTimeout, raw, err)
		}
	}
}

func TestLoadReportsEveryProblemAtOnce(t *testing.T) {
	_, err := Load(env(map[string]string{EnvPort: "http", EnvLogLevel: "loud", EnvShutdownTimeout: "-1"}))
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{EnvPort, EnvSecretKey, EnvLogLevel, EnvShutdownTimeout} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %s: %v", want, err)
		}
	}
	if _, err := Load(env(map[string]string{EnvSecretKey: "sk_live_wrong"})); err == nil {
		t.Error("a key with the wrong prefix was accepted")
	}
}

// A missing, empty or blank key is not set, in the same sentence as every
// other template.
func TestLoadRefusesASecretKeyThatIsNotSet(t *testing.T) {
	const want = "FS_SECRET_KEY is not set. Create a secret key with " +
		"`farthershore backends keys create <business> --for all` and set it on this host " +
		"(it is shown once; " +
		"`farthershore docs read backend/connect` covers replacing a lost one)"
	for name, values := range map[string]map[string]string{
		"missing": {},
		"empty":   {EnvSecretKey: ""},
		"blank":   {EnvSecretKey: " \t\n"},
	} {
		_, err := Load(env(values))
		if err == nil {
			t.Errorf("%s: want an error", name)
			continue
		}
		if err.Error() != want {
			t.Errorf("%s: err = %q, want %q", name, err, want)
		}
	}
}

// A key that is not a Farther Shore secret key is one of the problems listed
// at startup, and the message never repeats the key.
func TestLoadRefusesASecretKeyWithTheWrongPrefix(t *testing.T) {
	const want = "FS_SECRET_KEY must start with fsrt_live_ or fsrt_test_"
	for _, key := range []string{"sk_live_wrong", "fsrt_wrong", "fsrt_live-x", " fsrt_live_x"} {
		_, err := Load(env(map[string]string{EnvSecretKey: key, EnvPort: "http"}))
		if err == nil {
			t.Errorf("%q was accepted", key)
			continue
		}
		if !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), EnvPort) {
			t.Errorf("%q: err = %v, want %q beside the other problem", key, err, want)
		}
		if strings.Contains(err.Error(), key) {
			t.Errorf("%q: the error repeats the key: %v", key, err)
		}
	}
	for _, key := range []string{"fsrt_live_x", "fsrt_test_x"} {
		if _, err := Load(env(map[string]string{EnvSecretKey: key})); err != nil {
			t.Errorf("%q was refused: %v", key, err)
		}
	}
}

func TestLoadSelectsOneDeployment(t *testing.T) {
	for name, want := range map[string]backend.EnvironmentSelector{
		"production": backend.Production(),
		"pr-41":      backend.Preview("pr-41"),
	} {
		cfg, err := Load(env(map[string]string{EnvSecretKey: "fsrt_test_x", EnvBackend: "backend", EnvEnvironment: name}))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Backend != "backend" || cfg.Environment == nil || *cfg.Environment != want {
			t.Errorf("%s: backend %q, environment %v, want %v", name, cfg.Backend, cfg.Environment, want)
		}
	}
}

func TestLoadRefusesABackendWithoutAnEnvironment(t *testing.T) {
	_, err := Load(env(map[string]string{EnvSecretKey: "fsrt_test_x", EnvBackend: "backend"}))
	if err == nil || !strings.Contains(err.Error(), EnvBackend) || !strings.Contains(err.Error(), EnvEnvironment) {
		t.Errorf("err = %v, want one that names both variables", err)
	}
	// The same sentence in every template.
	const want = "FS_BACKEND is set but FS_ENVIRONMENT is not. Set FS_ENVIRONMENT to production " +
		"or to the name of a preview environment, or unset FS_BACKEND"
	if err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}
