package api

import (
	"errors"
	"log/slog"
	"net/http"

	"api/internal/example"

	backend "github.com/farther-shore/backend-go"
)

func handleHealthz() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		encode(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

// handleReadyz says whether this replica can serve traffic. It is not ready
// until the SDK has loaded its configuration, without which every protected
// route refuses requests.
func handleReadyz(fs *backend.Client) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !fs.IsReady() {
			encode(w, http.StatusServiceUnavailable, map[string]bool{"ready": false})
			return
		}
		encode(w, http.StatusOK, map[string]bool{"ready": true})
	})
}

// handleExample greets a signed-in member and reports what the request used.
// The usage rides the response as signed headers, with no extra network call.
func handleExample(logger *slog.Logger) backend.HandlerFunc {
	type request struct {
		Message string `json:"message"`
	}
	type response struct {
		Message  string `json:"message"`
		MemberID string `json:"memberId"`
		Org      string `json:"org"`
		PlanID   string `json:"planId"`
	}
	return func(fs *backend.Context, w http.ResponseWriter, r *http.Request) error {
		member, err := backend.RequireMember(fs)
		if err != nil {
			return err
		}
		input, err := decode[request](r)
		if err != nil {
			return err
		}
		greeting, err := example.Greet(input.Message)
		if errors.Is(err, example.ErrMessageTooLong) {
			return refuse(w, http.StatusUnprocessableEntity, "message_too_long", "message must be 280 characters or fewer")
		}
		if err != nil {
			return err
		}

		usage := backend.Usage{Meter: "example_units", Values: map[string]int64{"example_units": greeting.Units}}
		if _, err := fs.Report(r.Context(), usage); err != nil {
			return err
		}
		logger.InfoContext(r.Context(), "greeted", "org", fs.Principal.OrgID, "request_id", fs.RequestID)
		encode(w, http.StatusOK, response{
			Message:  greeting.Message,
			MemberID: member.MemberID,
			Org:      fs.Principal.OrgID,
			PlanID:   fs.SignedContext.CompiledPlanID,
		})
		return nil
	}
}
