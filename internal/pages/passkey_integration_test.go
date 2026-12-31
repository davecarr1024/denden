//go:build integration

package pages_test

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/passkeytest"
)

// asksOwner puts a question to the owner of a passkey, and returns it.
func (s *site) asksOwner(id, origin, key string) *decisionv1.ApproveRequest {
	s.t.Helper()
	der, err := base64.StdEncoding.DecodeString(key)
	s.must(err)
	brief := ringing()
	brief.Sections = append(brief.Sections, &decisionv1.Section{Heading: "How to go back", Text: "Ring no more."})
	question := &decisionv1.ApproveRequest{Brief: brief, Owner: &decisionv1.Owner{Origin: origin, Keys: [][]byte{der}}}
	passkeytest.Ask(s.t, s.tasks, id, question)
	return question
}

func TestTheOwnerSaysYesWithAPasskey(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.person.Store(decision.Approve.Name)
	origin := strings.Replace(s.URL, "127.0.0.1", "localhost", 1) // A passkey is for a name.
	tab := browser.Open(t, origin+"/passkey")
	tab.Resize(390, 844)

	// Without any place for passkeys, or after a refusal, the page says so.
	const status = `document.getElementById("passkey-status").textContent`
	browser.Eval[any](tab, `navigator.credentials.create = () => Promise.reject(new DOMException("no", "NotAllowedError"))`)
	browser.Eval[any](tab, `document.getElementById("make-passkey").click()`)
	tab.Wait(status + ` === "No passkey was made (NotAllowedError)."`)

	tab.AddPasskeys()
	browser.Eval[any](tab, `delete navigator.credentials.create`)
	browser.Eval[any](tab, `document.getElementById("make-passkey").click()`)
	tab.Wait(status + ` === "Your passkey is ready."`)
	question := s.asksOwner("a", origin, tab.Text("#passkey-key"))

	load(tab, `location.assign("/decision?id=a%2Fapprove")`)
	if wide := browser.Eval[bool](tab, `document.documentElement.scrollWidth > innerWidth`); wide {
		t.Error("the page is wider than the phone")
	}
	if got := browser.Eval[string](tab, `document.querySelector("form pre").textContent`); got != decision.Statement("a/approve", question) {
		t.Errorf("the page shows %q to sign", got)
	}
	const (
		press = `document.querySelector('[value="yes"]').click()`
		said  = `document.getElementById("send-status").textContent`
	)
	// A yes has no conditions.
	browser.Eval[any](tab, `document.querySelector("textarea").value = "But blue."`)
	browser.Eval[any](tab, press)
	tab.Wait(said + `.startsWith("A yes is to exactly what is shown.")`)
	browser.Eval[any](tab, `document.querySelector("textarea").value = ""`)
	// Nor is it sent without the passkey.
	browser.Eval[any](tab, `navigator.credentials.get = () => Promise.reject(new DOMException("no", "NotAllowedError"))`)
	browser.Eval[any](tab, press)
	tab.Wait(said + `.startsWith("Nothing was sent")`)
	browser.Eval[any](tab, `delete navigator.credentials.get`)
	// After a refusal, such as of the wrong passkey, another can be used.
	browser.Eval[any](tab, `window.realFetch = window.fetch; window.fetch = () => Promise.resolve(new Response("", { status: 409 }))`)
	browser.Eval[any](tab, press)
	tab.Wait(said + `.startsWith("Could not confirm your answer (HTTP 409)") && document.querySelector('[name="signature"]').value === ""`)
	browser.Eval[any](tab, `window.fetch = window.realFetch`)

	browser.Eval[any](tab, press)
	tab.Wait(`location.pathname === "/for-you" && !document.querySelector("#open article")`)
	got, err := s.tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: "a/approve"}))
	s.must(err)
	approval := &decisionv1.Approval{}
	s.must(got.Msg.Task.Outcome.GetValue().UnmarshalTo(approval))
	if approval.Response.Choice != decision.Yes || len(approval.Signature.GetSignature()) == 0 {
		t.Errorf("the approval is %v", approval)
	}
	s.expect("/decision?id=a%2Fapprove", http.StatusOK, `<p class="said">Yes, build it</p>`)
}

func TestNobodyElseSaysYesForTheOwner(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.person.Store(decision.Approve.Name)
	for _, id := range []string{"a", "b"} {
		s.asksOwner(id, "https://den.example", "")
	}
	s.expect("/for-you", http.StatusOK, `href="/decision?id=a%2Fapprove"`, "Hear about &lt;decisions&gt;")
	s.expect("/decision?id=a%2Fapprove", http.StatusOK, `name="asks" value="owner"`, "Ask for changes", "<details open><summary>How to go back", `<pre id="statement">Yes to: Hear about &lt;decisions&gt;`)
	s.lacks("/decision?id=a%2Fapprove", "Tell me more")
	for form, want := range map[string]int{
		"id=a%2Fapprove&choice=yes":                         http.StatusConflict,
		"id=a%2Fapprove&choice=yes&asks=owner":              http.StatusConflict,
		"id=a%2Fapprove&choice=yes&asks=owner&signature=AA": http.StatusConflict,
		"id=a%2Fapprove&choice=yes&asks=owner&signature=AAAA&client_data=e30%3D&authenticator_data=AAAA": http.StatusConflict,
		"id=b%2Fapprove&choice=no&asks=owner&signature=AAAA&text=Rather+not.":                            http.StatusSeeOther,
	} {
		if got := s.post("same-origin", form); got != want {
			t.Errorf("%s gave %d, want %d", form, got, want)
		}
	}
	s.expect("/decision?id=a%2Fapprove", http.StatusOK, "<form")
	s.expect("/decision?id=b%2Fapprove", http.StatusOK, `<p class="said">No. Rather not.</p>`)
}
