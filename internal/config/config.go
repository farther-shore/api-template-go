// Package config reads the service's configuration from the environment.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
)

// Config is everything the service reads from its environment.
type Config struct {
	// Port is the TCP port to listen on.
	Port string
	// SecretKey is the Farther Shore secret key.
	SecretKey string
	// FartherShoreURL overrides the Farther Shore API. Empty means production.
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
		Port:            valueOr(getenv("PORT"), "3000"),
		SecretKey:       getenv("FS_SECRET_KEY"),
		FartherShoreURL: getenv("FS_CORE_URL"),
		InstanceID:      valueOr(getenv("INSTANCE_ID"), getenv("HOSTNAME")),
		LogLevel:        slog.LevelInfo,
		ShutdownTimeout: 20 * time.Second,
	}
	var problems []error

	if port, err := strconv.Atoi(cfg.Port); err != nil || port < 0 || port > 65535 {
		problems = append(problems, fmt.Errorf("PORT %q is not a port number", cfg.Port))
	}
	if cfg.SecretKey == "" {
		problems = append(problems, errors.New("FS_SECRET_KEY is not set"))
	} else if !strings.HasPrefix(cfg.SecretKey, "fsrt_") {
		problems = append(problems, errors.New("FS_SECRET_KEY must start with fsrt_"))
	}
	if raw := getenv("LOG_LEVEL"); raw != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(raw)); err != nil {
			problems = append(problems, fmt.Errorf("LOG_LEVEL %q is not one of debug, info, warn, error", raw))
		}
	}
	if raw := getenv("SHUTDOWN_TIMEOUT"); raw != "" {
		timeout, err := time.ParseDuration(raw)
		if err != nil || timeout <= 0 {
			problems = append(problems, fmt.Errorf("SHUTDOWN_TIMEOUT %q is not a positive duration such as 20s", raw))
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
