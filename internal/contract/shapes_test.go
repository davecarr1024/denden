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
	listed := contract.ReadShapes(readShapes(t))
	for key := range contractsInCode(t) {
		name, version, _ := strings.Cut(key, " ")
		parts, err := contract.Shape(name)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(listed[key], parts) {
			line, hint := shapeLine(listed, name, version, parts), ""
			if line == key {
				hint = "\nNothing in its shape changed. Unless something means something else now, take the raise back: " +
					"a changed contract of a child needs none."
			}
			t.Errorf("add this line at the end of shapes.txt, and never change another of %s:\n%s%s", key, line, hint)
		}
	}
}

// shapeLine is what a list needs to say that a version has these parts.
func shapeLine(listed map[string][]string, name, version string, parts []string) string {
	number, _ := strconv.Atoi(version)
	var before []string
	for earlier := range number {
		if found, ok := listed[name+" "+strconv.Itoa(earlier)]; ok {
			before = found
		}
	}
	entries := parts
	if before != nil {
		entries = nil
		for _, part := range before {
			if !slices.Contains(parts, part) {
				entries = append(entries, "-"+part)
			}
		}
		for _, part := range parts {
			if !slices.Contains(before, part) {
				entries = append(entries, "+"+part)
			}
		}
	}
	return strings.Join(append([]string{name, version}, entries...), " ")
}

func TestALaterLineSaysOnlyWhatDiffers(t *testing.T) {
	t.Parallel()
	const first = "# a list\na.B 1 x y\n"
	line := shapeLine(contract.ReadShapes(first), "a.B", "2", []string{"y", "z"})
	if line != "a.B 2 -x +z" {
		t.Errorf("the line is %q", line)
	}
	if got := contract.ReadShapes(first + line + "\n")["a.B 2"]; !slices.Equal(got, []string{"y", "z"}) {
		t.Errorf("version 2 has %v", got)
	}
	same := shapeLine(contract.ReadShapes(first), "a.B", "2", []string{"x", "y"})
	if got := contract.ReadShapes(first + same + "\n")["a.B 2"]; same != "a.B 2" || !slices.Equal(got, []string{"x", "y"}) {
		t.Errorf("a version with the same shape is listed as %q, with %v", same, got)
	}
}

// What is on main stays at the start of the list, so that no line says something else.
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
	now := contract.ReadShapes(readShapes(t))
	for key, parts := range contract.ReadShapes(onMain) {
		if !slices.Equal(now[key], parts) {
			t.Errorf("shapes.txt no longer says of %s what it says on main: restore that line", key)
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
	without := func(i int) []string { return slices.Delete(slices.Clone(parts), i, i+1) }
	var taken int
	d.Version = 1
	for i := range parts {
		contract.AddShape(name, 0, without(i))
		if d.Takes(0) {
			taken++
		}
	}
	// A field or a type may have been added, and the method may not have changed.
	if taken == 0 || taken == len(parts) {
		t.Errorf("took %d of %d", taken, len(parts))
	}
	// Some part may be added: the last one that was taken.
	var less []string
	for i := range parts {
		contract.AddShape(name, 0, without(i))
		if d.Takes(0) {
			less = without(i)
		}
	}
	more := append(slices.Clone(parts), "gone")
	for _, c := range []struct {
		why      string
		versions [][]string // From 101 on. The contract's version is the one after them.
		want     bool
	}{
		{"one step that adds", [][]string{less}, true},
		{"a raise that adds nothing", [][]string{parts}, false},
		{"something is gone", [][]string{more}, false},
		{"an earlier raise that added nothing", [][]string{less, less}, false},
		{"a later step lost a part", [][]string{less, more}, false},
	} {
		for i, shape := range c.versions {
			contract.AddShape(name, int32(101+i), shape)
		}
		d.Version = int32(101 + len(c.versions))
		if got := d.Takes(101); got != c.want {
			t.Errorf("%s: taken is %t", c.why, got)
		}
	}
	// A version in between that is not listed could have changed anything.
	contract.AddShape(name, 201, less)
	d.Version = 203
	if d.Takes(201) || d.Takes(204) || !d.Takes(203) {
		t.Error("only its own version is taken without a whole list")
	}
	contract.AddShape("no.such.Contract", 1, less)
	if (contract.Definition{Name: "no.such.Contract", Version: 2}).Takes(1) {
		t.Error("a contract that this program does not have takes an old version")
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
	// A message that is no option is looked through, and kept.
	file := &descriptorpb.FileDescriptorProto{SourceCodeInfo: &descriptorpb.SourceCodeInfo{}}
	if value, err = contract.CanonicalJSON(file, protojson.MarshalOptions{}); err != nil || len(value.(map[string]any)) != 1 {
		t.Errorf("a file with no options became %v, %v", value, err)
	}
}
