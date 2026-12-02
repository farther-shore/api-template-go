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
	EnvPort            = "PORT"
	EnvSecretKey       = backend.SecretKeyEnv
	EnvFartherShoreURL = "FS_CORE_URL"
	EnvInstanceID      = "INSTANCE_ID"
	EnvHostname        = "HOSTNAME"
	EnvLogLevel        = "LOG_LEVEL"
	EnvShutdownTimeout = "SHUTDOWN_TIMEOUT"
)

const (
	defaultPort            = "3000"
	defaultShutdownTimeout = 20 * time.Second
	// secretKeyPrefix starts every Farther Shore secret key. The SDK checks
	// the rest when the client is created.
	secretKeyPrefix = "fsrt_"
)

// Config is everything the service reads from its environment.
type Config struct {
	// Port is the TCP port to listen on.
	Port string
	// SecretKey is the Farther Shore secret key.
	SecretKey string
	// FartherShoreURL overrides the Farther Shore API, for testing against a
	// non-production platform. Empty means production.
	FartherShoreURL string
	// InstanceID names this replica in the health status it reports. It
	// defaults to the host name, which is the pod name on Kubernetes.
	InstanceID string
	LogLevel   slog.Level
	// ShutdownTimeout bounds how long in-flight requests get to finish.
	ShutdownTimeout time.Duration
}

// Load reads the configuration through getenv. It reports every problem it
// finds at once, so a deploy does not fail on them one at a time.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		Port:            valueOr(getenv(EnvPort), defaultPort),
		SecretKey:       getenv(EnvSecretKey),
		FartherShoreURL: getenv(EnvFartherShoreURL),
		InstanceID:      valueOr(getenv(EnvInstanceID), getenv(EnvHostname)),
		LogLevel:        slog.LevelInfo,
		ShutdownTimeout: defaultShutdownTimeout,
	}
	var problems []error
	if port, err := strconv.Atoi(cfg.Port); err != nil || port < 0 || port > 65535 {
		problems = append(problems, fmt.Errorf("%s %q is not a port number", EnvPort, cfg.Port))
	}
	if cfg.SecretKey == "" {
		problems = append(problems, fmt.Errorf("%s is not set", EnvSecretKey))
	} else if !strings.HasPrefix(cfg.SecretKey, secretKeyPrefix) {
		problems = append(problems, fmt.Errorf("%s must start with %s", EnvSecretKey, secretKeyPrefix))
	}
	if raw := getenv(EnvLogLevel); raw != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(raw)); err != nil {
			problems = append(problems, fmt.Errorf("%s %q is not one of debug, info, warn, error", EnvLogLevel, raw))
		}
	}
	if raw := getenv(EnvShutdownTimeout); raw != "" {
		timeout, err := time.ParseDuration(raw)
		if err != nil || timeout <= 0 {
			problems = append(problems, fmt.Errorf("%s %q is not a positive duration such as 20s", EnvShutdownTimeout, raw))
		}
		cfg.ShutdownTimeout = timeout
	}
	return cfg, errors.Join(problems...)
}

func valueOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
