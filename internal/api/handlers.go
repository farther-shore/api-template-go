package api

import (
	"errors"
	"net/http"

	"api/internal/example"

	backend "github.com/farther-shore/backend-go"
)

// exampleMeter and exampleMeasure name the meter the example route reports,
// as declared in the business. Rename them along with the business.
const (
	exampleMeter   = "example_units"
	exampleMeasure = "example_units"
)

// This service's own error codes, beside the SDK's.
const (
	// codeMessageTooLong is answered with 422.
	codeMessageTooLong = "message_too_long"
	// codeNotFound is answered with 404, for a path no route serves.
	codeNotFound = "not_found"
)

func handleHealthz() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		encode(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

// readyBody is what GET /readyz answers. Error is set only when the service
// is not ready, and is all the answer says about why.
type readyBody struct {
	Ready bool         `json:"ready"`
	Error NotReadyCode `json:"error,omitempty"`
}

// handleReadyz says whether this replica can serve traffic. It is not ready
// until the SDK has loaded its configuration, without which every protected
// route refuses requests, and it is not ready once the process is stopping.
func handleReadyz(fs *backend.Client, readiness *Readiness) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if code, notReady := readiness.NotReady(fs.IsReady()); notReady {
			encode(w, http.StatusServiceUnavailable, readyBody{Ready: false, Error: code})
			return
		}
		encode(w, http.StatusOK, readyBody{Ready: true})
	})
}

// handleExample greets a signed-in member and reports what the request used.
// The usage rides the response as signed headers, with no extra network call.
func handleExample() backend.HandlerFunc {
	type request struct {
		Message string `json:"message"`
	}
	type response struct {
		Message  string `json:"message"`
		MemberID string `json:"memberId"`
		Org      string `json:"org"`
		PlanID   string `json:"planId"`
	}
	return func(fsc *backend.Context, w http.ResponseWriter, r *http.Request) error {
		member, err := backend.RequireMember(fsc)
		if err != nil {
			return err
		}
		input, err := decode[request](r)
		if err != nil {
			return err
		}
		greeting, err := example.Greet(input.Message)
		if errors.Is(err, example.ErrMessageTooLong) {
			return refuse(w, http.StatusUnprocessableEntity, codeMessageTooLong, "message must be 280 characters or fewer")
		}
		if err != nil {
			return err
		}

		usage := backend.Usage{Meter: exampleMeter, Values: map[string]int64{exampleMeasure: greeting.Units}}
		if _, err := fsc.Report(r.Context(), usage); err != nil {
			return err
		}
		encode(w, http.StatusOK, response{
			Message:  greeting.Message,
			MemberID: member.MemberID,
			Org:      fsc.Principal.OrgID,
			PlanID:   fsc.SignedContext.CompiledPlanID,
		})
		return nil
	}
}
