package api

import (
	"errors"
	"sync/atomic"

	backend "github.com/farther-shore/backend-go"
)

// NotReadyCode is the one word a not-ready GET /readyz answers as its error.
// The probe is open, so it says nothing else: the reason in full is in the
// logs. The Node, Python and Rust templates answer the same words for the
// same causes.
type NotReadyCode string

// Every NotReadyCode.
const (
	// NotReadyStarting means the first attempt to load the configuration
	// has not finished.
	NotReadyStarting NotReadyCode = "starting"
	// NotReadyKeyRejected means the platform refused the secret key.
	NotReadyKeyRejected NotReadyCode = "key_rejected"
	// NotReadyStopping means the process was told to stop.
	NotReadyStopping NotReadyCode = "stopping"
	// NotReadyUnavailable means anything else: the platform could not be
	// reached, or it refused the load.
	NotReadyUnavailable NotReadyCode = "unavailable"
)

// Readiness is what startup and shutdown tell the readiness probe. The SDK
// alone decides whether the service is ready; this only remembers why it is
// not. It is safe for concurrent use.
type Readiness struct {
	cause    atomic.Pointer[NotReadyCode]
	stopping atomic.Bool
}

// NewReadiness returns the readiness of a service that has not finished its
// first attempt to load its configuration.
func NewReadiness() *Readiness {
	readiness := &Readiness{}
	readiness.set(NotReadyStarting)
	return readiness
}

func (r *Readiness) set(code NotReadyCode) { r.cause.Store(&code) }

// LoadFailed records that an attempt to load the configuration failed with
// err.
func (r *Readiness) LoadFailed(err error) { r.set(notReadyCodeFor(err)) }

// Loaded records that the configuration loaded. If the SDK says it is not
// ready after this, the cause is none of the ones startup can name.
func (r *Readiness) Loaded() { r.set(NotReadyUnavailable) }

// Stop records that the process was told to stop. There is no way back.
func (r *Readiness) Stop() { r.stopping.Store(true) }

// NotReady reports whether the service is not ready and, when it is not,
// why. sdkReady is whether the SDK has loaded its configuration.
func (r *Readiness) NotReady(sdkReady bool) (code NotReadyCode, notReady bool) {
	if r.stopping.Load() {
		return NotReadyStopping, true
	}
	if sdkReady {
		return "", false
	}
	return *r.cause.Load(), true
}

// notReadyCodeFor is the word for a failed attempt to load the configuration.
func notReadyCodeFor(err error) NotReadyCode {
	var refused *backend.Error
	if errors.As(err, &refused) && refused.Code == backend.ErrorCodeInvalidToken {
		return NotReadyKeyRejected
	}
	return NotReadyUnavailable
}
