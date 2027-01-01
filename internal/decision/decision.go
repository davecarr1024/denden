// Package decision holds the one contract by which a person decides anything. What the
// person is shown is a brief, which a task before it made for this question.
package decision

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	"github.com/davecarr1024/denden/internal/contract"
)

// MaxText is the most bytes that a person can say in one response.
const MaxText = 4000

// Decide is fulfilled by a person.
var Decide = contract.Must[*decisionv1.DecideRequest, *decisionv1.Response]("denden.decision.v1.DecisionService.Decide").
	Promising(func(in *decisionv1.DecideRequest, out *decisionv1.Response) error { return answers(in.Brief, out) }).
	Lapsing(answerWithin)

// answerWithin is how long a question that may lapse waits, as DecideRequest says.
func answerWithin(in *decisionv1.DecideRequest) time.Duration {
	if in.GetQuestionExpires() && len(in.GetBrief().GetOptions()) <= 1 {
		return 7 * 24 * time.Hour
	}
	return 0
}

// answers checks that a response says one thing, and only what was offered.
func answers(brief *decisionv1.Brief, r *decisionv1.Response) error {
	said := 0
	for _, is := range []bool{r.Choice != "", r.Defer, r.TellMore} {
		if is {
			said++
		}
	}
	switch {
	case said > 1:
		return errors.New("a response is one of an option, a deferral, and a wish to be told more")
	case said == 0 && strings.TrimSpace(r.Text) == "":
		return errors.New("the response says nothing")
	case len(r.Text) > MaxText:
		return fmt.Errorf("the text is longer than %d bytes", MaxText)
	case r.Choice != "" && !slices.ContainsFunc(brief.GetOptions(), func(o *decisionv1.Option) bool { return o.Key == r.Choice }):
		return errors.New("the choice is not one of the options")
	}
	return nil
}

// Complete checks that a person can decide with a brief. Whoever makes one promises it.
func Complete(brief *decisionv1.Brief) error {
	if brief.Title == "" || brief.Summary == "" || len(brief.Options) == 0 {
		return errors.New("a brief needs a title, a summary, and an option")
	}
	keys := map[string]bool{}
	for _, o := range brief.Options {
		if o.Key == "" || o.Label == "" || keys[o.Key] {
			return errors.New("each option of a brief needs a label and a key of its own")
		}
		keys[o.Key] = true
	}
	for _, link := range brief.Links {
		if at, isURL := link.Target.(*decisionv1.Link_Url); isURL {
			if u, err := url.Parse(at.Url); err != nil || u.Scheme != "https" || u.Host == "" {
				return errors.New("a link of a brief has no https address")
			}
		}
	}
	return nil
}
