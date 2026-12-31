package contract_test

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"

	"github.com/davecarr1024/denden/internal/contract"
)

// shapes.txt holds the parts of every published version of every contract from the
// one that was current when the list began. Like the list of hashes, its lines never
// change: a later program trusts them to say what an unfinished task was asked for.
func TestEveryContractHasItsShapeListed(t *testing.T) {
	t.Parallel()
	listed := shapeLines(t, readShapes(t))
	for key := range contractsInCode(t) {
		name, _, _ := strings.Cut(key, " ")
		parts, err := contract.Shape(name)
		if err != nil {
			t.Fatal(err)
		}
		if want := strings.Join(parts, " "); listed[key] != want {
			t.Errorf("shapes.txt needs this line, and never another for %s:\n%s %s", key, key, want)
		}
	}
}

func TestNoShapeOnMainIsChanged(t *testing.T) {
	t.Parallel()
	found, err := git(".", "ls-tree", "--full-tree", "--name-only", mainRef, "--", shapesPath)
	if err != nil {
		t.Fatal(err)
	}
	if found == "" {
		return // The list is new.
	}
	onMain, err := git(".", "show", mainRef+":"+shapesPath)
	if err != nil {
		t.Fatal(err)
	}
	listed := shapeLines(t, readShapes(t))
	for key, parts := range shapeLines(t, onMain) {
		if listed[key] != parts {
			t.Errorf("the line of %s in shapes.txt is not as on main: restore it", key)
		}
	}
}

const shapesPath = "internal/contract/shapes.txt"

func readShapes(t *testing.T) string {
	t.Helper()
	text, err := os.ReadFile("shapes.txt")
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func shapeLines(t *testing.T, text string) map[string]string {
	t.Helper()
	lines := map[string]string{}
	for line := range strings.Lines(text) {
		name, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		version, parts, _ := strings.Cut(rest, " ")
		if _, err := strconv.Atoi(version); err == nil {
			lines[name+" "+version] = parts
		}
	}
	return lines
}

func TestAProgramTakesAnOlderVersionOnlyIfOptionalThingsWereAdded(t *testing.T) {
	t.Parallel()
	const name = "denden.testing.v1.ArithmeticService.Sum"
	d, err := contract.Find(name)
	if err != nil {
		t.Fatal(err)
	}
	parts, err := contract.Shape(name)
	if err != nil {
		t.Fatal(err)
	}
	d.Version = 100
	without := func(i int) []string { return slices.Delete(slices.Clone(parts), i, i+1) }
	var taken int
	for i := range parts {
		contract.AddShape(name, int32(i), without(i))
		if d.Takes(int32(i)) {
			taken++
		}
	}
	// A field or a type may have been added, and the method may not have changed.
	if taken == 0 || taken == len(parts) {
		t.Errorf("took %d of %d", taken, len(parts))
	}
	contract.AddShape(name, 90, parts)
	contract.AddShape(name, 91, append(slices.Clone(parts), "gone"))
	contract.AddShape(name, 101, without(0))
	for version, want := range map[int32]bool{100: true, 90: false, 91: false, 101: false, 99: false} {
		if got := d.Takes(version); got != want {
			t.Errorf("version %d is taken: %t, want %t", version, got, want)
		}
	}
	if _, err := contract.Shape("nothing"); err == nil {
		t.Error("no such name has a shape")
	}
	if _, err := contract.Shape("denden.testing.v1.ArithmeticService"); err == nil {
		t.Error("a service is not a contract")
	}
}

// Proto3 packs by default, so a field that says so is the same field.
func TestSayingPackedIsNoChange(t *testing.T) {
	t.Parallel()
	location := (&descriptorpb.SourceCodeInfo_Location{}).ProtoReflect().Descriptor()
	if path := contract.MessageShape(location).Field[0]; path.GetOptions().Packed != nil {
		t.Errorf("%s still says that it is packed", path.GetName())
	}
}

// Saying that something is deprecated is no change to it.
func TestDeprecationIsNoChange(t *testing.T) {
	t.Parallel()
	value, err := contract.CanonicalJSON(&descriptorpb.FieldDescriptorProto{
		Name: proto.String("a"), Options: &descriptorpb.FieldOptions{Deprecated: proto.Bool(true)},
	}, protojson.MarshalOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := value.(map[string]any)["options"]; ok {
		t.Errorf("options remain in %v", value)
	}
}
