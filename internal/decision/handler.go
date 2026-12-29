package decision

import (
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
)

const (
	// Path is where the form of a decision is sent.
	Path = "/decide"
	// next is the page that a person sees afterwards.
	next = "/for-you"
	// decider is who a response from a page is recorded as. Records can become public, so
	// it does not say who it was.
	decider = "a person on the pages"
)

// signatureIn reads what the browser returned for a passkey, or nil if none was used for a
// yes. A form keeps it after a yes that was lost, and another answer needs none.
func signatureIn(r *http.Request) (*decisionv1.Signature, error) {
	if r.PostFormValue("choice") != Yes || r.PostFormValue("signature") == "" {
		return nil, nil
	}
	clientData, clientErr := base64.StdEncoding.DecodeString(r.PostFormValue("client_data"))
	authenticator, authenticatorErr := base64.StdEncoding.DecodeString(r.PostFormValue("authenticator_data"))
	signature, signatureErr := base64.StdEncoding.DecodeString(r.PostFormValue("signature"))
	return &decisionv1.Signature{ClientData: clientData, AuthenticatorData: authenticator, Signature: signature},
		errors.Join(clientErr, authenticatorErr, signatureErr)
}

// Handler takes what a person responds on a page, and records it as the answer to the
// task that asked. A task's question never changes and is answered once, so a response is
// to exactly what was shown, and a second click changes nothing.
//
// It is apart from the pages, which Denden may change by itself.
func Handler(tasks taskv1connect.TaskServiceClient, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A browser says where a form was, and no page can alter that. It says so only on
		// https and on this machine, so that nothing is decided over anything else.
		if r.Header.Get("Sec-Fetch-Site") != "same-origin" {
			http.Error(w, "Decide on Denden's own page, over https or on its machine.", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		// What cannot be read could be what the person said beside a yes.
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Denden could not read this. Go back, and try a shorter text.", http.StatusBadRequest)
			return
		}
		response := &decisionv1.Response{Choice: r.PostFormValue("choice"), Text: strings.TrimSpace(r.PostFormValue("text"))}
		switch r.PostFormValue("say") {
		case "defer":
			response.Defer = true
		case "more":
			response.TellMore = true
		}
		var value *anypb.Any
		var err error
		version := Decide.Version
		if r.PostFormValue("asks") == "owner" {
			version = Approve.Version
			var signature *decisionv1.Signature
			if signature, err = signatureIn(r); err == nil {
				value, err = anypb.New(&decisionv1.Approval{Response: response, Signature: signature})
			}
		} else {
			value, err = anypb.New(response)
		}
		if err == nil {
			_, err = tasks.Answer(r.Context(), connect.NewRequest(&taskv1.AnswerRequest{
				Id: r.PostFormValue("id"), By: decider, ContractVersion: version, Value: value,
			}))
		}
		if err != nil {
			log.WarnContext(r.Context(), "a response was not taken", "error", err)
			http.Error(w, "Denden did not take this. It may have been answered already, or nothing was said. Go back and look.", http.StatusConflict)
			return
		}
		http.Redirect(w, r, next, http.StatusSeeOther)
	})
}
