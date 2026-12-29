package decision

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"google.golang.org/protobuf/proto"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/passkey"
)

// The keys of the options of a question that only the owner answers.
const (
	Yes = "yes"
	No  = "no"
)

// Approve is fulfilled by the owner of a project. The server checks the signature when the
// answer arrives, so a yes that the owner did not sign is no answer.
var Approve = contract.Must[*decisionv1.ApproveRequest, *decisionv1.Approval]("denden.decision.v1.ApprovalService.Approve").
	Promising(approves)

func approves(in *decisionv1.ApproveRequest, out *decisionv1.Approval) error {
	r := out.Response
	if r == nil {
		return errors.New("the approval says nothing")
	}
	if err := answers(in.Brief, r); err != nil {
		return err
	}
	switch {
	case r.TellMore:
		return errors.New("all that there is to tell is on the page")
	case r.Choice == Yes && r.Text != "":
		return errors.New("a yes is to exactly what was asked")
	case r.Choice != Yes && out.Signature != nil:
		return errors.New("only a yes is signed")
	case r.Choice != Yes:
		return nil
	case out.Signature == nil:
		return errors.New("a yes needs the owner's passkey")
	}
	challenge := sha256.Sum256([]byte(Statement(in)))
	s := out.Signature
	return passkey.Verify(passkey.Signature{ClientData: s.ClientData, AuthenticatorData: s.AuthenticatorData, Signature: s.Signature},
		challenge[:], in.Owner.GetOrigin(), in.Owner.GetKeys())
}

// Statement is the text that a yes signs. It names the question in words, and all of what
// was asked by its hash.
func Statement(in *decisionv1.ApproveRequest) string {
	// It fails only for text that no stored question can hold.
	all, _ := proto.MarshalOptions{Deterministic: true}.Marshal(in)
	return fmt.Sprintf("Yes to: %s\n%s\nThe whole question: %x", visible(in.Brief.GetTitle()), visible(in.Brief.GetSummary()), sha256.Sum256(all))
}

// visible leaves out what a page would not show as it is.
func visible(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return '\uFFFD'
	}, text)
}
