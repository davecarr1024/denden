// The list in published-contracts.txt, at listPath, holds a hash of every published version of every
// contract. A published version never changes: one test compares the list with
// the code, and another with the list on main. Rules written in Go, such as
// those added by Promising, are not covered, nor is what an Any field holds.
package contract_test

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"

	contractv1 "github.com/davecarr1024/denden/gen/denden/contract/v1"
	// Every package under proto/ must be linked in, so that its contracts are seen.
	_ "github.com/davecarr1024/denden/gen/denden/change/v1"
	_ "github.com/davecarr1024/denden/gen/denden/decision/v1"
	_ "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	_ "github.com/davecarr1024/denden/gen/denden/plan/v1"
	_ "github.com/davecarr1024/denden/gen/denden/planning/v1"
	_ "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	_ "github.com/davecarr1024/denden/gen/denden/review/v1"
	_ "github.com/davecarr1024/denden/gen/denden/task/v1"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	_ "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/internal/contract"
)

const (
	// The list has this one path in the repository, on main and in every proposed
	// tree. Changing it switches the comparison with main off for one landing.
	listPath = "internal/contract/published-contracts.txt"
	mainRef  = "refs/remotes/origin/main"
	// Contracts in these packages are for tests, and are never published.
	testingPrefix = "denden.testing."
)

// hashContract covers the method and its options, and every message and enum
// that its input and output reach through fields. Comments, the order of
// declarations, deprecation, and types that are not reached do not count. Only
// proto3 is handled: elsewhere, more than the declarations decides what a value
// means.
func hashContract(method protoreflect.MethodDescriptor) (string, error) {
	shape := protodesc.ToMethodDescriptorProto(method)
	// Effects are a set.
	declared := proto.CloneOf(proto.GetExtension(shape.Options, contractv1.E_Contract).(*contractv1.Contract))
	slices.Sort(declared.Effects)
	declared.Effects = slices.Compact(declared.Effects)
	proto.SetExtension(shape.Options, contractv1.E_Contract, declared)
	parts := map[string]any{}
	var errs []error
	include := func(name string, message proto.Message) {
		value, err := canonicalJSON(message, protojson.MarshalOptions{})
		parts[name], errs = value, append(errs, err)
	}
	include("method", shape)
	// Above, the enum values in options are written as names only.
	numbered, err := canonicalJSON(shape, protojson.MarshalOptions{UseEnumNumbers: true})
	parts["method, numbered"], errs = numbered, append(errs, err)
	var add func(protoreflect.Descriptor)
	add = func(d protoreflect.Descriptor) {
		name := string(d.FullName())
		if _, seen := parts[name]; seen {
			return
		}
		if d.ParentFile().Syntax() != protoreflect.Proto3 {
			errs = append(errs, fmt.Errorf("%s is not proto3, which a contract's types must be", name))
			return
		}
		switch d := d.(type) {
		case protoreflect.EnumDescriptor:
			if d.Options().(*descriptorpb.EnumOptions).GetAllowAlias() {
				errs = append(errs, fmt.Errorf("%s has allow_alias, which a contract's types may not", name))
			}
			include(name, enumShape(d))
		case protoreflect.MessageDescriptor:
			include(name, messageShape(d))
			for i := range d.Fields().Len() {
				field := d.Fields().Get(i)
				if m := field.Message(); m != nil {
					add(m)
				}
				if e := field.Enum(); e != nil {
					add(e)
				}
			}
		}
	}
	// The file of the method may be neither that of its input nor of its output.
	if method.ParentFile().Syntax() != protoreflect.Proto3 {
		errs = append(errs, fmt.Errorf("%s is not proto3, which a contract's method must be", method.FullName()))
	}
	add(method.Input())
	add(method.Output())
	// encoding/json writes the keys of a map in order.
	all, err := json.Marshal(parts)
	return fmt.Sprintf("%x", sha256.Sum256(all)), errors.Join(append(errs, err)...)
}

// canonicalJSON leaves out deprecation, and reads protojson back, because
// protojson varies its spacing on purpose.
func canonicalJSON(message proto.Message, as protojson.MarshalOptions) (any, error) {
	message = proto.Clone(message)
	forgetDeprecation(message.ProtoReflect())
	text, err := as.Marshal(message)
	if err != nil {
		return nil, err
	}
	var value any
	err = json.Unmarshal(text, &value)
	return value, err
}

// forgetDeprecation clears "deprecated" from the options of a descriptor and of
// everything in it, and drops options that then say nothing.
func forgetDeprecation(descriptor protoreflect.Message) {
	descriptor.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		switch {
		case field.IsExtension() || field.Message() == nil:
		case field.IsList():
			for i := range value.List().Len() {
				forgetDeprecation(value.List().Get(i).Message())
			}
		case field.Name() == "options":
			options := value.Message()
			// Not every kind of options has it.
			if deprecated := options.Descriptor().Fields().ByName("deprecated"); deprecated != nil {
				options.Clear(deprecated)
			}
			if proto.Size(options.Interface()) == 0 {
				descriptor.Clear(field)
			}
		default:
			forgetDeprecation(value.Message())
		}
		return true
	})
}

// messageShape is a message without its nested declarations, which count only
// if a field reaches them, and with fields and oneofs in the order of their
// numbers.
func messageShape(message protoreflect.MessageDescriptor) *descriptorpb.DescriptorProto {
	shape := protodesc.ToDescriptorProto(message)
	shape.NestedType, shape.EnumType, shape.Extension = nil, nil, nil
	shape.ReservedRange, shape.ReservedName = nil, nil
	for i, field := range shape.Field {
		// Proto3 packs by default, so saying so changes nothing.
		if field.GetOptions().GetPacked() {
			field.Options.Packed = nil
		}
		// Set it always, whether or not the generator wrote it down.
		field.JsonName = proto.String(message.Fields().Get(i).JSONName())
	}
	slices.SortFunc(shape.Field, func(a, b *descriptorpb.FieldDescriptorProto) int {
		return cmp.Compare(a.GetNumber(), b.GetNumber())
	})
	var oneofs []*descriptorpb.OneofDescriptorProto
	moved := map[int32]int32{}
	for _, field := range shape.Field {
		if field.OneofIndex == nil {
			continue
		}
		from := field.GetOneofIndex()
		if _, ok := moved[from]; !ok {
			moved[from] = int32(len(oneofs))
			oneofs = append(oneofs, shape.OneofDecl[from])
		}
		field.OneofIndex = proto.Int32(moved[from])
	}
	shape.OneofDecl = oneofs
	return shape
}

func enumShape(enum protoreflect.EnumDescriptor) *descriptorpb.EnumDescriptorProto {
	shape := protodesc.ToEnumDescriptorProto(enum)
	shape.ReservedRange, shape.ReservedName = nil, nil
	slices.SortFunc(shape.Value, func(a, b *descriptorpb.EnumValueDescriptorProto) int {
		return cmp.Compare(a.GetNumber(), b.GetNumber())
	})
	return shape
}

// parseList reads lines of "name version hash". Each entry is keyed by the name
// and version.
func parseList(text string) (map[string]string, error) {
	entries := map[string]string{}
	for line := range strings.Lines(text) {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		if len(fields) != 3 {
			return nil, fmt.Errorf("want \"name version hash\", not %q", line)
		}
		key := fields[0] + " " + fields[1]
		if _, ok := entries[key]; ok {
			return nil, fmt.Errorf("%s is listed twice", key)
		}
		if strings.HasPrefix(key, testingPrefix) {
			return nil, fmt.Errorf("%s is only for tests, and must not be listed", key)
		}
		entries[key] = fields[2]
	}
	return entries, nil
}

// What to do about a line that brokenPromises refuses.
const (
	restore = ". A line on main is never changed or removed: restore it in " + listPath +
		", and publish a new version of the contract instead. If your branch is only behind main, rebase it."
	remove = ". Remove this line from " + listPath + ". If it is already on main, fetch main with " +
		"\"git fetch origin +refs/heads/main:" + mainRef + "\"."
)

// brokenPromises says which published entries are no longer as they were, and
// which new ones are for no contract that the code has.
func brokenPromises(published, now, code map[string]string) []string {
	var broken []string
	for _, key := range slices.Sorted(maps.Keys(published)) {
		switch hash, ok := now[key]; {
		case !ok:
			broken = append(broken, key+" is published on main, but was removed"+restore)
		case hash != published[key]:
			broken = append(broken, key+" is published on main, but was changed"+restore)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(now)) {
		if published[key] == "" && code[key] == "" {
			broken = append(broken, key+" is new, but the code has no such contract"+remove)
		}
	}
	return broken
}

// git runs a command in the repository that holds dir. Variables such as
// GIT_DIR, which a hook sets, would point it at another one.
func git(dir string, args ...string) (string, error) {
	command := exec.Command("git", args...)
	command.Dir = dir
	command.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "GIT_") })
	out, err := command.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		err = fmt.Errorf("%w: %s", err, exit.Stderr)
	}
	if err != nil {
		err = fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return string(out), err
}

// listOn returns the list as it is at a commit.
func listOn(dir, ref string) (string, error) {
	found, err := git(dir, "ls-tree", "--full-tree", "--name-only", ref, "--", listPath)
	// Every proposed tree must hold the list, so a commit without it can only be before its first landing.
	if err != nil || found == "" {
		return "", err
	}
	return git(dir, "show", ref+":"+listPath)
}

// readList reads the list of the proposed tree that holds dir. A symlink would
// read the same, but then main would hold no list at listPath.
func readList(dir string) (string, error) {
	root, err := git(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	path := filepath.Join(strings.TrimSuffix(root, "\n"), listPath)
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s must be a regular file", listPath)
	}
	text, err := os.ReadFile(path)
	return string(text), err
}

func listInTree(t *testing.T) map[string]string {
	t.Helper()
	text, err := readList(".")
	if err != nil {
		t.Fatalf("cannot read the list at %s: %v", listPath, err)
	}
	entries, err := parseList(text)
	if err != nil {
		t.Fatalf("%s: %v", listPath, err)
	}
	return entries
}

// contractsInCode returns a hash of every contract that could be published.
func contractsInCode(t *testing.T) map[string]string {
	t.Helper()
	hashes := map[string]string{}
	protoregistry.GlobalFiles.RangeFiles(func(file protoreflect.FileDescriptor) bool {
		for i := range file.Services().Len() {
			methods := file.Services().Get(i).Methods()
			for j := range methods.Len() {
				method := methods.Get(j)
				name := string(method.FullName())
				if !proto.HasExtension(method.Options(), contractv1.E_Contract) ||
					strings.HasPrefix(name, testingPrefix) {
					continue
				}
				d, err := contract.Find(name)
				if err != nil {
					t.Error(err)
					continue
				}
				hash, err := hashContract(method)
				if err != nil {
					t.Errorf("%s: %v", name, err)
					continue
				}
				hashes[name+" "+strconv.Itoa(int(d.Version))] = hash
			}
		}
		return true
	})
	return hashes
}

func TestEveryContractIsListedAsItIs(t *testing.T) {
	t.Parallel()
	listed := listInTree(t)
	for key, hash := range contractsInCode(t) {
		switch listed[key] {
		case hash:
		case "":
			t.Errorf("%s is not listed. Add this line to %s:\n%s %s", key, listPath, key, hash)
		default:
			t.Errorf("%s is not what was published. A published version never changes: "+
				"publish a new version of the contract, by raising its version in proto/, "+
				"running make generate, and adding the line that this test then prints to %s. "+
				"Only if this version is not on main yet, replace its line with:\n%s %s",
				key, listPath, key, hash)
		}
	}
}

// A contract in a package that nothing here imports would go unseen.
func TestEveryProtoFileIsLinked(t *testing.T) {
	t.Parallel()
	root := os.DirFS("../../proto")
	err := fs.WalkDir(root, ".", func(path string, _ fs.DirEntry, err error) error {
		if err != nil || filepath.Ext(path) != ".proto" {
			return err
		}
		if _, err := protoregistry.GlobalFiles.FindFileByPath(path); err != nil {
			t.Errorf("proto/%s is not linked: import its Go package in this file", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPublishedVersionsAreAsOnMain(t *testing.T) {
	t.Parallel()
	text, err := listOn(".", mainRef)
	if err != nil {
		t.Fatalf("cannot read the list on main, so cannot tell whether a published version "+
			"changed. If main is missing or old, run \"git fetch origin +refs/heads/main:%s\".\n%v",
			mainRef, err)
	}
	published, err := parseList(text)
	if err != nil {
		t.Fatalf("%s on main: %v", listPath, err)
	}
	for _, broken := range brokenPromises(published, listInTree(t), contractsInCode(t)) {
		t.Error(broken)
	}
}

func TestOnlyNewEntriesAreAccepted(t *testing.T) {
	t.Parallel()
	published := map[string]string{"a.B 1": "x", "a.C 1": "y"}
	code := map[string]string{"a.B 2": "z", "a.C 1": "y"}
	for _, test := range []struct {
		name string
		now  map[string]string
		want []string
	}{
		{"an added entry", map[string]string{"a.B 1": "x", "a.C 1": "y", "a.B 2": "z"}, nil},
		{"a changed entry", map[string]string{"a.B 1": "z", "a.C 1": "y"},
			[]string{"a.B 1 is published on main, but was changed" + restore}},
		{"a removed entry", map[string]string{"a.B 1": "x"},
			[]string{"a.C 1 is published on main, but was removed" + restore}},
		{"an entry for nothing", map[string]string{"a.B 1": "x", "a.C 1": "y", "a.B 3": "z"},
			[]string{"a.B 3 is new, but the code has no such contract" + remove}},
	} {
		if got := brokenPromises(published, test.now, code); !slices.Equal(got, test.want) {
			t.Errorf("%s: got %q, want %q", test.name, got, test.want)
		}
	}
}

func TestListRejects(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ text, want string }{
		{"a.B 1", "want"},
		{"a.B 1 x\na.B 1 y", "listed twice"},
		{"denden.testing.v1.S.Sum 1 x", "only for tests"},
	} {
		_, err := parseList(test.text)
		expectError(t, err, test.want)
	}
}

// The list is read from a repository made here.
func TestListOnMain(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		args = append([]string{"-c", "user.name=test", "-c", "user.email=test@localhost",
			"-c", "commit.gpgsign=false"}, args...)
		if _, err := git(dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	expectList := func(want string) {
		t.Helper()
		if got, err := listOn(dir, "HEAD"); err != nil || got != want {
			t.Errorf("got %q, %v; want %q", got, err, want)
		}
	}

	run("init", "--quiet")
	run("commit", "--quiet", "--allow-empty", "--message", "before the list")
	expectList("")
	// A list beside the test, as after moving the package, is not the list.
	beside := filepath.Join(dir, "internal", "moved")
	full := filepath.Join(dir, listPath)
	for _, path := range []string{beside, filepath.Dir(full)} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	moved := filepath.Join(beside, filepath.Base(listPath))
	if err := os.WriteFile(moved, []byte("a.B 1 x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := readList(beside)
	expectError(t, err, listPath)

	if err := os.Symlink(moved, full); err != nil {
		t.Fatal(err)
	}
	_, err = readList(beside)
	expectError(t, err, listPath+" must be a regular file")

	if err := os.Rename(moved, full); err != nil {
		t.Fatal(err)
	}
	if got, err := readList(beside); err != nil || got != "a.B 1 x\n" {
		t.Errorf("got %q, %v", got, err)
	}
	run("add", "--all")
	run("commit", "--quiet", "--message", "the list")
	expectList("a.B 1 x\n")
	_, err = listOn(dir, mainRef)
	expectError(t, err, mainRef)
}

func TestGitIgnoresGitVariables(t *testing.T) {
	t.Setenv("GIT_DIR", t.TempDir())
	if _, err := git(".", "rev-parse", "--git-dir"); err != nil {
		t.Error(err)
	}
}

// The hash is tried on changed copies of a test contract, which has a nested
// type, a map, and a oneof. An enum is added to it.
func TestHash(t *testing.T) {
	t.Parallel()
	original := protodesc.ToFileDescriptorProto(testingv1.File_denden_testing_v1_testing_proto)
	message := func(file *descriptorpb.FileDescriptorProto, name string) *descriptorpb.DescriptorProto {
		i := slices.IndexFunc(file.MessageType, func(m *descriptorpb.DescriptorProto) bool { return m.GetName() == name })
		return file.MessageType[i]
	}
	draft := func(file *descriptorpb.FileDescriptorProto) *descriptorpb.MethodDescriptorProto {
		methods := file.Service[1].Method
		i := slices.IndexFunc(methods, func(m *descriptorpb.MethodDescriptorProto) bool { return m.GetName() == "Draft" })
		return methods[i]
	}
	option := func(file *descriptorpb.FileDescriptorProto, change func(*contractv1.Contract)) {
		options := draft(file).Options
		declared := proto.CloneOf(proto.GetExtension(options, contractv1.E_Contract).(*contractv1.Contract))
		change(declared)
		proto.SetExtension(options, contractv1.E_Contract, declared)
	}
	// Adds an enum, and to the nested type a field of it and a list of numbers.
	withMood := func(file *descriptorpb.FileDescriptorProto) {
		value := func(name string, number int32) *descriptorpb.EnumValueDescriptorProto {
			return &descriptorpb.EnumValueDescriptorProto{Name: proto.String(name), Number: proto.Int32(number)}
		}
		file.EnumType = []*descriptorpb.EnumDescriptorProto{{
			Name:  proto.String("Mood"),
			Value: []*descriptorpb.EnumValueDescriptorProto{value("MOOD_UNSPECIFIED", 0), value("GLAD", 1), value("SAD", 2)},
		}}
		note := message(file, "Note")
		note.Field = append(note.Field, &descriptorpb.FieldDescriptorProto{
			Name: proto.String("mood"), Number: proto.Int32(2), TypeName: proto.String(".denden.testing.v1.Mood"),
			Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
			Type:  descriptorpb.FieldDescriptorProto_TYPE_ENUM.Enum(),
		}, &descriptorpb.FieldDescriptorProto{
			Name: proto.String("counts"), Number: proto.Int32(4),
			Label: descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
			Type:  descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(),
		})
	}
	hashCopy := func(t *testing.T, change func(*descriptorpb.FileDescriptorProto)) (string, error) {
		t.Helper()
		file := proto.CloneOf(original)
		change(file)
		built, err := protodesc.NewFile(file, protoregistry.GlobalFiles)
		if err != nil {
			t.Fatal(err)
		}
		return hashContract(built.Services().ByName("WritingService").Methods().ByName("Draft"))
	}
	hashOf := func(t *testing.T, change func(*descriptorpb.FileDescriptorProto)) string {
		t.Helper()
		hash, err := hashCopy(t, change)
		if err != nil {
			t.Fatal(err)
		}
		return hash
	}
	compiled, err := protoregistry.GlobalFiles.FindDescriptorByName("denden.testing.v1.WritingService.Draft")
	if err != nil {
		t.Fatal(err)
	}
	copied := hashOf(t, func(*descriptorpb.FileDescriptorProto) {})
	if got, err := hashContract(compiled.(protoreflect.MethodDescriptor)); err != nil || got != copied {
		t.Fatalf("a rebuilt copy has hash %s, not %s: %v", copied, got, err)
	}
	withMood(original)
	option(original, func(c *contractv1.Contract) {
		c.Effects = []contractv1.Effect{contractv1.Effect_EFFECT_READ_NETWORK, contractv1.Effect_EFFECT_SPEND_MONEY}
	})
	before := hashOf(t, func(*descriptorpb.FileDescriptorProto) {})

	for _, test := range []struct {
		name    string
		changes bool
		change  func(*descriptorpb.FileDescriptorProto)
	}{
		{"a field", true, func(f *descriptorpb.FileDescriptorProto) {
			message(f, "DraftRequest").Field[0].Name = proto.String("tone")
		}},
		{"a field leaving its oneof", true, func(f *descriptorpb.FileDescriptorProto) {
			message(f, "DraftRequest").Field[5].OneofIndex = nil
		}},
		{"an option", true, func(f *descriptorpb.FileDescriptorProto) {
			option(f, func(c *contractv1.Contract) { c.Reusable = false })
		}},
		{"an effect", true, func(f *descriptorpb.FileDescriptorProto) {
			option(f, func(c *contractv1.Contract) { c.Effects = []contractv1.Effect{contractv1.Effect_EFFECT_SPEND_MONEY} })
		}},
		{"a nested type", true, func(f *descriptorpb.FileDescriptorProto) {
			message(f, "Note").Field[0].Type = descriptorpb.FieldDescriptorProto_TYPE_BYTES.Enum()
		}},
		{"a type that contains itself", true, func(f *descriptorpb.FileDescriptorProto) {
			note := message(f, "Note")
			note.Field = append(note.Field, &descriptorpb.FieldDescriptorProto{
				Name: proto.String("replies"), Number: proto.Int32(3), TypeName: proto.String(".denden.testing.v1.Note"),
				Label: descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
				Type:  descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
			})
		}},
		{"a renamed enum value", true, func(f *descriptorpb.FileDescriptorProto) {
			f.EnumType[0].Value[1].Name = proto.String("HAPPY")
		}},
		{"the order of enum values", false, func(f *descriptorpb.FileDescriptorProto) {
			slices.Reverse(f.EnumType[0].Value[1:])
		}},
		{"the order of effects, and repeats", false, func(f *descriptorpb.FileDescriptorProto) {
			option(f, func(c *contractv1.Contract) {
				c.Effects = []contractv1.Effect{c.Effects[1], c.Effects[0], c.Effects[1]}
			})
		}},
		{"the default packing, written out", false, func(f *descriptorpb.FileDescriptorProto) {
			message(f, "Note").Field[2].Options = &descriptorpb.FieldOptions{Packed: proto.Bool(true)}
		}},
		{"packing turned off", true, func(f *descriptorpb.FileDescriptorProto) {
			message(f, "Note").Field[2].Options = &descriptorpb.FieldOptions{Packed: proto.Bool(false)}
		}},
		{"deprecation", false, func(f *descriptorpb.FileDescriptorProto) {
			yes := proto.Bool(true)
			draft(f).Options.Deprecated = yes
			message(f, "Note").Options = &descriptorpb.MessageOptions{Deprecated: yes}
			message(f, "Note").Field[0].Options = &descriptorpb.FieldOptions{Deprecated: yes}
			f.EnumType[0].Options = &descriptorpb.EnumOptions{Deprecated: yes}
			f.EnumType[0].Value[1].Options = &descriptorpb.EnumValueOptions{Deprecated: yes}
		}},
		{"comments", false, func(f *descriptorpb.FileDescriptorProto) {
			f.SourceCodeInfo = &descriptorpb.SourceCodeInfo{Location: []*descriptorpb.SourceCodeInfo_Location{
				{Path: []int32{4, 0}, Span: []int32{0, 0, 1}, LeadingComments: proto.String("new")},
			}}
		}},
		{"the order of declarations", false, func(f *descriptorpb.FileDescriptorProto) {
			slices.Reverse(f.MessageType)
			slices.Reverse(f.Service[1].Method)
			slices.Reverse(message(f, "DraftRequest").Field)
		}},
		{"unrelated types", false, func(f *descriptorpb.FileDescriptorProto) {
			message(f, "SumRequest").Field[0].Name = proto.String("numbers")
			message(f, "Note").NestedType = []*descriptorpb.DescriptorProto{{Name: proto.String("Unused")}}
			f.MessageType = append(f.MessageType, &descriptorpb.DescriptorProto{Name: proto.String("New")})
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := hashOf(t, test.change); (got != before) != test.changes {
				t.Errorf("changing %s: hash %s, before %s", test.name, got, before)
			}
		})
	}

	for _, test := range []struct {
		want   string
		change func(*descriptorpb.FileDescriptorProto)
	}{
		{"allow_alias", func(f *descriptorpb.FileDescriptorProto) {
			f.EnumType[0].Options = &descriptorpb.EnumOptions{AllowAlias: proto.Bool(true)}
			f.EnumType[0].Value[2].Number = proto.Int32(1)
		}},
	} {
		_, err := hashCopy(t, test.change)
		expectError(t, err, test.want)
	}
}

// A service may be in a file of its own, apart from its messages, so the syntax
// of each counts.
func TestOnlyProto3IsHashed(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ syntax, message, want string }{
		{"proto3", ".denden.testing.v1.DraftRequest", ""},
		{"proto2", ".denden.testing.v1.DraftRequest", "x.S.M is not proto3"},
		{"proto3", ".google.protobuf.DescriptorProto", "google.protobuf.DescriptorProto is not proto3"},
	} {
		options := &descriptorpb.MethodOptions{}
		proto.SetExtension(options, contractv1.E_Contract, &contractv1.Contract{Version: 1})
		file, err := protodesc.NewFile(&descriptorpb.FileDescriptorProto{
			Name: proto.String("x.proto"), Package: proto.String("x"), Syntax: proto.String(test.syntax),
			Dependency: []string{"denden/testing/v1/testing.proto", "google/protobuf/descriptor.proto"},
			Service: []*descriptorpb.ServiceDescriptorProto{{
				Name: proto.String("S"),
				Method: []*descriptorpb.MethodDescriptorProto{{
					Name: proto.String("M"), Options: options,
					InputType: proto.String(test.message), OutputType: proto.String(test.message),
				}},
			}},
		}, protoregistry.GlobalFiles)
		if err != nil {
			t.Fatal(err)
		}
		_, err = hashContract(file.Services().Get(0).Methods().Get(0))
		if test.want == "" {
			if err != nil {
				t.Error(err)
			}
			continue
		}
		expectError(t, err, test.want)
	}
}

// The numbered form of the options holds the numbers of their enum values.
func TestOptionEnumsHaveNumbers(t *testing.T) {
	t.Parallel()
	study, err := protoregistry.GlobalFiles.FindDescriptorByName("denden.testing.v1.WritingService.Study")
	if err != nil {
		t.Fatal(err)
	}
	got, err := canonicalJSON(study.Options(), protojson.MarshalOptions{UseEnumNumbers: true})
	want := map[string]any{"[denden.contract.v1.contract]": map[string]any{
		"version": 1.0, "effects": []any{1.0, 2.0},
	}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, %v; want %v", got, err, want)
	}
}
