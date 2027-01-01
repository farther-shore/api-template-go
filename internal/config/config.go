// Package config reads the service's configuration from the environment.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	backend "github.com/farther-shore/backend-go"
)

// The environment variables the service reads. The Farther Shore SDK reads
// none of these itself: the service passes their values to it in code.
const (
	EnvHost            = "HOST"
	EnvPort            = "PORT"
	EnvSecretKey       = backend.SecretKeyEnv
	EnvBackend         = "FS_BACKEND"
	EnvEnvironment     = "FS_ENVIRONMENT"
	EnvFartherShoreURL = "FS_CORE_URL"
	EnvHostname        = "HOSTNAME"
	EnvLogLevel        = "LOG_LEVEL"
	EnvShutdownTimeout = "SHUTDOWN_TIMEOUT_SECONDS"
)

const (
	defaultPort            = "3000"
	defaultShutdownTimeout = 20 * time.Second
	// secretKeyLivePrefix and secretKeyTestPrefix are how a Farther Shore
	// secret key starts. The SDK checks the rest when the client is created.
	secretKeyLivePrefix = "fsrt_live_"
	secretKeyTestPrefix = "fsrt_test_"
	// secretKeyGuidance says what to do about a secret key that is not set.
	// The other templates say the same.
	secretKeyGuidance = "Create a secret key with " +
		"`farthershore backends keys create <business> --for all` and set it on this host " +
		"(it is shown once; " +
		"`farthershore docs read backend/connect` covers replacing a lost one)"
	// backendWithoutEnvironment says what to do about a backend named without
	// its environment. The other templates say the same.
	backendWithoutEnvironment = EnvBackend + " is set but " + EnvEnvironment + " is not. " +
		"Set " + EnvEnvironment + " to production or to the name of a preview environment, " +
		"or unset " + EnvBackend
	// productionEnvironment is the FS_ENVIRONMENT value that selects
	// production. Any other value names a preview.
	productionEnvironment = "production"
)

// Config is everything the service reads from its environment.
type Config struct {
	// Host is the one interface to listen on, such as 127.0.0.1 behind a
	// private tunnel. Empty means every interface.
	Host string
	// Port is the TCP port to listen on. 0 asks for any free port.
	Port string
	// SecretKey is the Farther Shore secret key.
	SecretKey string
	// Backend is the slug or id of the one backend this process serves. Empty
	// means the one the secret key selects.
	Backend string
	// Environment is the one environment this process serves. Nil means every
	// environment the secret key serves.
	Environment *backend.EnvironmentSelector
	// FartherShoreURL overrides the Farther Shore API, for testing against a
	// non-production platform. Empty means production.
	FartherShoreURL string
	// InstanceID names this replica in the health status it reports. It is
	// the host name, which is the pod name on Kubernetes.
	InstanceID string
	LogLevel   slog.Level
	// ShutdownTimeout bounds the whole shutdown, from the stop signal to the
	// process exiting: in-flight requests finishing, then usage still being
	// delivered.
	ShutdownTimeout time.Duration
}

// Load reads the configuration through getenv. It reports every problem it
// finds at once, so a deploy does not fail on them one at a time.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		Host:            getenv(EnvHost),
		Port:            valueOr(getenv(EnvPort), defaultPort),
		SecretKey:       getenv(EnvSecretKey),
		Backend:         getenv(EnvBackend),
		Environment:     environmentNamed(getenv(EnvEnvironment)),
		FartherShoreURL: getenv(EnvFartherShoreURL),
		InstanceID:      getenv(EnvHostname),
		LogLevel:        slog.LevelInfo,
		ShutdownTimeout: defaultShutdownTimeout,
	}
	var problems []error
	if port, err := strconv.Atoi(cfg.Port); err != nil || port < 0 || port > 65535 {
		problems = append(problems, fmt.Errorf("%s %q is not a port number", EnvPort, cfg.Port))
	}
	// An empty value, or one of only spaces, is not set.
	if strings.TrimSpace(cfg.SecretKey) == "" {
		problems = append(problems, fmt.Errorf("%s is not set. %s", EnvSecretKey, secretKeyGuidance))
	} else if !strings.HasPrefix(cfg.SecretKey, secretKeyLivePrefix) && !strings.HasPrefix(cfg.SecretKey, secretKeyTestPrefix) {
		// The key itself is never part of the message.
		problems = append(problems, fmt.Errorf("%s must start with %s or %s", EnvSecretKey, secretKeyLivePrefix, secretKeyTestPrefix))
	}
	if cfg.Backend != "" && cfg.Environment == nil {
		problems = append(problems, errors.New(backendWithoutEnvironment))
	}
	if raw := getenv(EnvLogLevel); raw != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(raw)); err != nil {
			problems = append(problems, fmt.Errorf("%s %q is not one of debug, info, warn, error", EnvLogLevel, raw))
		}
	}
	if raw := getenv(EnvShutdownTimeout); raw != "" {
		seconds, err := strconv.Atoi(raw)
		if err != nil || seconds <= 0 {
			problems = append(problems, fmt.Errorf("%s %q is not a whole number of seconds above zero", EnvShutdownTimeout, raw))
		} else {
			cfg.ShutdownTimeout = time.Duration(seconds) * time.Second
		}
	}
	return cfg, errors.Join(problems...)
}

// environmentNamed returns the environment name selects, or nil without one.
func environmentNamed(name string) *backend.EnvironmentSelector {
	if name == "" {
		return nil
	}
	selected := backend.Preview(name)
	if name == productionEnvironment {
		selected = backend.Production()
	}
	return &selected
}

func valueOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
