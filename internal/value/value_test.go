package value_test

import (
	"bytes"
	"encoding/hex"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"google.golang.org/protobuf/types/known/typepb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/internal/value"
)

const (
	sourceURL = "type.googleapis.com/denden.knowledge.v1.Source"
	limit     = 1 << 20
)

func pack(t *testing.T, message proto.Message) *anypb.Any {
	t.Helper()
	packed, err := anypb.New(message)
	if err != nil {
		t.Fatal(err)
	}
	return packed
}

func canonical(t *testing.T, v *anypb.Any) *anypb.Any {
	t.Helper()
	got, err := value.Canonical(v)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// field encodes a text field, which need not exist in any message.
func field(number protowire.Number, text string) []byte {
	return protowire.AppendString(protowire.AppendTag(nil, number, protowire.BytesType), text)
}

func TestCanonicalKeepsTheMeaning(t *testing.T) {
	t.Parallel()
	for name, message := range map[string]proto.Message{
		"filled": &knowledgev1.Source{Uri: "https://example.com", Revision: "abc123"},
		"empty":  &knowledgev1.Source{},
		"nested": &knowledgev1.Version{Ref: &knowledgev1.Ref{Item: "a", Version: 1}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := canonical(t, pack(t, message)).UnmarshalNew()
			if err != nil || !proto.Equal(got, message) {
				t.Errorf("got {%v}, %v; want {%v}", got, err, message)
			}
		})
	}
}

func TestEqualValuesHaveOneEncoding(t *testing.T) {
	t.Parallel()
	uri, revision := field(1, "https://example.com"), field(2, "abc123")
	want := canonical(t, &anypb.Any{TypeUrl: sourceURL, Value: slices.Concat(uri, revision)})
	for _, test := range []struct {
		name  string
		value *anypb.Any
	}{
		{"fields in another order", &anypb.Any{TypeUrl: sourceURL, Value: slices.Concat(revision, uri)}},
		{"a field sent twice", &anypb.Any{TypeUrl: sourceURL, Value: slices.Concat(field(1, "replaced"), uri, revision)}},
		{"another host in the type URL", &anypb.Any{TypeUrl: "example.com/denden.knowledge.v1.Source", Value: slices.Concat(uri, revision)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := canonical(t, test.value); !proto.Equal(got, want) {
				t.Errorf("got {%v}, want {%v}", got, want)
			}
		})
	}
}

func TestMapsHaveOneEncoding(t *testing.T) {
	t.Parallel()
	entries := map[string]any{}
	for _, key := range strings.Split("abcdefghijklmnop", "") {
		entries[key] = true
	}
	message, err := structpb.NewStruct(entries)
	if err != nil {
		t.Fatal(err)
	}
	want := canonical(t, pack(t, message))
	// Go visits a map in a new order each time.
	for range 20 {
		if got := canonical(t, pack(t, message)); !bytes.Equal(got.Value, want.Value) {
			t.Fatal("the same map was encoded in two ways")
		}
	}
}

func TestCanonicalRejects(t *testing.T) {
	t.Parallel()
	unknown := field(99, "from a newer program")
	nested := protowire.AppendBytes(protowire.AppendTag(nil, 1, protowire.BytesType), unknown)
	for _, test := range []struct {
		name  string
		value *anypb.Any
		want  string
	}{
		{"no value", nil, "a value is required"},
		{"no type", &anypb.Any{}, "cannot be read"},
		{"unknown type", &anypb.Any{TypeUrl: "type.googleapis.com/no.such.Type"}, "cannot be read"},
		{"malformed bytes", &anypb.Any{TypeUrl: sourceURL, Value: []byte{0xff}}, "cannot be read"},
		{"unknown field", &anypb.Any{TypeUrl: sourceURL, Value: unknown}, "has fields that denden.knowledge.v1.Source does not"},
		{"time that JSON cannot express", pack(t, &timestamppb.Timestamp{Nanos: -1}), "cannot be written as JSON"},
		{
			"unknown nested field",
			&anypb.Any{TypeUrl: "type.googleapis.com/denden.knowledge.v1.Version", Value: nested},
			"has fields that denden.knowledge.v1.Version does not",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, err := value.Canonical(test.value)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got {%v}, %v; want error %q", got, err, test.want)
			}
		})
	}
}

func TestSizeLimitIsExact(t *testing.T) {
	t.Parallel()
	// Bytes of this length need a tag and a length of three bytes.
	const overhead = 4
	largest := pack(t, wrapperspb.Bytes(make([]byte, limit-overhead)))
	if len(largest.Value) != limit {
		t.Fatalf("the test value has %d bytes, want %d", len(largest.Value), limit)
	}
	canonical(t, largest)

	_, err := value.Canonical(pack(t, wrapperspb.Bytes(make([]byte, limit-overhead+1))))

	if err == nil || !strings.Contains(err.Error(), "at most 1048576 bytes") {
		t.Errorf("one byte more = %v, want it refused", err)
	}
}

func TestFromStoredRebuildsACanonicalValue(t *testing.T) {
	t.Parallel()
	want := canonical(t, pack(t, &knowledgev1.Source{Uri: "https://example.com"}))
	if got := value.FromStored(string(want.MessageName()), want.Value); !proto.Equal(got, want) {
		t.Errorf("got {%v}, want {%v}", got, want)
	}
}

func TestCheckTextRejectsZeroBytes(t *testing.T) {
	t.Parallel()
	if err := value.CheckText("the source", "", "plain", "日本"); err != nil {
		t.Errorf("ordinary text was refused: %v", err)
	}
	err := value.CheckText("the source", "plain", "zero\x00byte")
	if err == nil || err.Error() != "the source contains a zero byte" {
		t.Errorf("error = %v, want it to name the source", err)
	}
}

func TestCanonicalRejectsWhatItCannotCheck(t *testing.T) {
	t.Parallel()
	hidden := &anypb.Any{TypeUrl: sourceURL, Value: field(99, "unknown")}
	unknown := &anypb.Any{TypeUrl: "type.googleapis.com/no.such.Type"}
	for name, message := range map[string]proto.Message{
		"an Any itself":     hidden,
		"an Any in a field": &knowledgev1.Version{Value: hidden},
		"an unknown type":   &knowledgev1.Version{Value: unknown},
		"an Any in a list":  &typepb.Type{Options: []*typepb.Option{{Value: hidden}}},
	} {
		_, err := value.Canonical(pack(t, message))
		if err == nil || !strings.Contains(err.Error(), "google.protobuf.Any") {
			t.Errorf("%s: error = %v, want a refusal", name, err)
		}
	}
}

// Views and repeated requests are matched by these bytes, so an upgrade that
// changes them would orphan everything stored before it.
func TestEncodingNeverChangesBetweenReleases(t *testing.T) {
	t.Parallel()
	message, err := structpb.NewStruct(map[string]any{"b": 1.5, "a": "x", "c": []any{true, nil}})
	if err != nil {
		t.Fatal(err)
	}
	const want = "0a080a016112031a01780a0e0a0162120911000000000000f83f0a0f0a0163120a32080a0220010a020800"
	if got := hex.EncodeToString(canonical(t, pack(t, message)).Value); got != want {
		t.Errorf("encoding = %s, want %s", got, want)
	}
}
