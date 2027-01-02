package develop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"
)

// listsWith is a repository's files with one list of shapes, and a stand-in for
// buf that runs a script.
func listsWith(t *testing.T, shapes, script string) (program string, files *os.Root) {
	t.Helper()
	dir := t.TempDir()
	program = filepath.Join(t.TempDir(), "buf")
	if err := errors.Join(
		os.MkdirAll(filepath.Join(dir, filepath.Dir(shapesList)), 0o700),
		os.WriteFile(filepath.Join(dir, shapesList), []byte(shapes), 0o600),
		os.WriteFile(program, []byte("#!/bin/sh\n"+script+"\n"), 0o700),
	); err != nil {
		t.Fatal(err)
	}
	files, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = files.Close() })
	return program, files
}

func commitWith(content string, err error) commitReader {
	return func(context.Context, string) (string, bool, error) { return content, true, err }
}

// A contract may have changed since an earlier round added its line.
func TestTheLinesOfAnEarlierRoundAreMadeAgain(t *testing.T) {
	t.Parallel()
	data, err := proto.Marshal(&descriptorpb.FileDescriptorSet{})
	if err != nil {
		t.Fatal(err)
	}
	set := filepath.Join(t.TempDir(), "set")
	if err := os.WriteFile(set, data, 0o600); err != nil {
		t.Fatal(err)
	}
	// The head has a.B 2 from an earlier round. This edit wrote a.B 3.
	program, files := listsWith(t, "# new words\na.B 1 x\na.B 2 +y\na.B 3 +z\n", "cat '"+set+"'")
	base, head := commitWith("# words\na.B 1 x\n", nil), commitWith("# words\na.B 1 x\na.B 2 +y\n", nil)
	if err := addLines(t.Context(), program, files, nil, base, head); err != nil {
		t.Fatal(err)
	}
	got, err := files.ReadFile(shapesList)
	if err != nil || string(got) != "# new words\na.B 1 x\na.B 3 +z\n" {
		t.Errorf("the list is %q, %v", got, err)
	}
}

// With options that the program cannot read, what was added by hand stays.
func TestTheListsStayWithOptionsThatTheProgramDoesNotHave(t *testing.T) {
	t.Parallel()
	declared := protodesc.ToFileDescriptorProto(descriptorpb.File_google_protobuf_descriptor_proto)
	data, err := proto.Marshal(&descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{
		declared,
		{Name: proto.String("denden/contract/v9/new.proto"), Syntax: proto.String("proto3")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	set := filepath.Join(t.TempDir(), "set")
	if err := os.WriteFile(set, data, 0o600); err != nil {
		t.Fatal(err)
	}
	program, files := listsWith(t, "a.B 1 x\n", "cat '"+set+"'")
	if err := addLines(t.Context(), program, files, nil, commitWith("", nil), commitWith("a.B 1 x\n", nil)); err != nil {
		t.Fatal(err)
	}
	if got, err := files.ReadFile(shapesList); err != nil || string(got) != "a.B 1 x\n" {
		t.Errorf("the list is %q, %v", got, err)
	}
}

// What can pass by itself is an error, and not a patch without its lines.
func TestWhatCannotBeReadOrRunIsAnError(t *testing.T) {
	t.Parallel()
	program, files := listsWith(t, "", "kill -9 $$")
	empty, away := commitWith("", nil), errors.New("away")
	if err := addLines(t.Context(), program, files, nil, empty, empty); err == nil {
		t.Error("a killed buf is no error")
	}
	if err := addLines(t.Context(), program, files, nil, commitWith("", away), empty); !errors.Is(err, away) {
		t.Errorf("a base that cannot be read gives %v", err)
	}
	if err := addLines(t.Context(), program, files, nil, empty, commitWith("", away)); !errors.Is(err, away) {
		t.Errorf("a head that cannot be read gives %v", err)
	}
	// A list over the limit is not cut short.
	large := strings.Repeat("#", listLimit+1)
	if err := os.WriteFile(filepath.Join(files.Name(), shapesList), []byte(large), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := addLines(t.Context(), program, files, nil, empty, empty); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("a list over the limit gives %v", err)
	}
	if err := files.Remove(shapesList); err != nil {
		t.Fatal(err)
	}
	// A list that is gone is left so.
	if err := addLines(t.Context(), program, files, nil, empty, empty); err != nil {
		t.Error(err)
	}
	// A pipe is not waited for.
	if err := syscall.Mkfifo(filepath.Join(files.Name(), shapesList), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := addLines(t.Context(), program, files, nil, empty, empty); err == nil {
		t.Error("a pipe is read as a list")
	}
}
