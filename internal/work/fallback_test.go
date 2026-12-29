package work

import (
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

func TestRegistrationsAreSeparateFromOrdinaryOffers(t *testing.T) {
	t.Parallel()
	primary := Implementation{offer: &taskv1.Offer{Contract: "write"}}
	other := primary.OnQuota("other-plan").Registered()
	review := Implementation{offer: &taskv1.Offer{Contract: "review"}}
	w := NewWorker("other", nil, nil, review, other)
	if primary.registered || len(w.offers) != 1 || w.offers[0] != review.offer || len(w.registrations) != 1 || w.registrations[0] != other.offer {
		t.Fatal("mixed ordinary and registered offers")
	}
	for _, p := range []*Postponement{
		{Delay: time.Hour, WaitingFor: "quota"},
		{Delay: time.Hour, WaitingFor: "quota", QuotaLimited: true},
		{Delay: time.Hour, WaitingFor: "input", Incompatible: true},
	} {
		got := finishError(p).GetPostpone()
		if p.QuotaLimited != got.QuotaLimited || p.Unavailable != got.Unavailable || p.Incompatible != got.Incompatible {
			t.Fatal("lost the provider's reason")
		}
	}
}
