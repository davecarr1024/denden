package develop

import (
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

// With options that the program cannot read, what was added by hand stays.
func TestTheListsStayWithOptionsThatTheProgramDoesNotHave(t *testing.T) {
	t.Parallel()
	declared := protodesc.ToFileDescriptorProto(descriptorpb.File_google_protobuf_descriptor_proto)
	data, err := proto.Marshal(&descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{
		declared,
		{
			Name: proto.String("y.proto"), Syntax: proto.String("proto3"),
			Dependency: []string{"google/protobuf/descriptor.proto"},
			Extension: []*descriptorpb.FieldDescriptorProto{{
				Name: proto.String("note"), Number: proto.Int32(50999),
				Extendee: proto.String(".google.protobuf.MethodOptions"),
				Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
				Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
			}},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	set := filepath.Join(t.TempDir(), "set")
	if err := os.WriteFile(set, data, 0o600); err != nil {
		t.Fatal(err)
	}
	program, files := listsWith(t, "a.B 1 x\n", "cat '"+set+"'")
	if err := addLines(t.Context(), program, files, nil); err != nil {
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
	if err := addLines(t.Context(), program, files, nil); err == nil {
		t.Error("a killed buf is no error")
	}
	// A list over the limit is not cut short.
	large := strings.Repeat("#", listLimit+1)
	if err := os.WriteFile(filepath.Join(files.Name(), shapesList), []byte(large), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := addLines(t.Context(), program, files, nil); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("a list over the limit gives %v", err)
	}
	if err := files.Remove(shapesList); err != nil {
		t.Fatal(err)
	}
	// A list that is gone is left so.
	if err := addLines(t.Context(), program, files, nil); err != nil {
		t.Error(err)
	}
	// A pipe is not waited for.
	if err := syscall.Mkfifo(filepath.Join(files.Name(), shapesList), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := addLines(t.Context(), program, files, nil); err == nil {
		t.Error("a pipe is read as a list")
	}
}
