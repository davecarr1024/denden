package view_test

import (
	"bytes"
	"encoding/hex"
	"testing"

	"google.golang.org/protobuf/types/known/anypb"

	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/view"
)

func question(typeName, input string) *anypb.Any {
	return &anypb.Any{TypeUrl: "type.googleapis.com/" + typeName, Value: []byte(input)}
}

func TestFingerprintDependsOnTheQuestion(t *testing.T) {
	t.Parallel()
	base := contract.Definition{Name: "service.Sum", Version: 1}
	original := view.Fingerprint(base, question("Request", "input"))

	for _, test := range []struct {
		name     string
		contract contract.Definition
		input    *anypb.Any
	}{
		{"contract", contract.Definition{Name: "service.Product", Version: 1}, question("Request", "input")},
		{"contract version", contract.Definition{Name: "service.Sum", Version: 2}, question("Request", "input")},
		{"input", base, question("Request", "other")},
		{"input type", base, question("Other", "input")},
		{"where the type ends and the input begins", base, question("Requesti", "nput")},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := view.Fingerprint(test.contract, test.input); bytes.Equal(got, original) {
				t.Errorf("another %s has the same fingerprint", test.name)
			}
		})
	}
	if again := view.Fingerprint(base, question("Request", "input")); !bytes.Equal(again, original) {
		t.Error("the same question has two fingerprints")
	}
}

// Stored views are found by fingerprints that an earlier release computed.
func TestFingerprintNeverChangesBetweenReleases(t *testing.T) {
	t.Parallel()
	const want = "4a3c000c7dbea7a85d26113eefe34b63edf7ca3501991586feac8ac31c7d0b38"
	got := view.Fingerprint(contract.Definition{Name: "service.Sum", Version: 1}, question("Request", "input"))
	if hex.EncodeToString(got) != want {
		t.Errorf("fingerprint = %x, want %s: every stored view would be lost", got, want)
	}
}
