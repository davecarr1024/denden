package develop_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	contractv1 "github.com/davecarr1024/denden/gen/denden/contract/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/develop"
)

const (
	shapesFile    = "internal/contract/shapes.txt"
	publishedFile = "internal/contract/published-contracts.txt"
	newContract   = "proto/denden/a/v1/a.proto"
)

// repositoryWithLists is a repository that has both lists of contracts, one of
// them without a newline at its end.
func repositoryWithLists(t *testing.T) (root, commit string) {
	t.Helper()
	root, _, _ = repository(t)
	command := exec.Command("sh", "-c", `mkdir -p internal/contract && printf '# shapes' >`+shapesFile+
		` && echo '# published' >`+publishedFile+` && git add -A &&
		git -c user.name=a -c user.email=a@example.com commit --quiet --no-gpg-sign -m lists && git rev-parse HEAD`)
	command.Dir = filepath.Join(root, "o", "r")
	out, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	return root, strings.TrimSpace(string(out))
}

// bufWithContract stands in for buf: it generates nothing, and builds files
// that hold one new contract. It returns the lines that those lack.
func bufWithContract(t *testing.T) (program string, shape, hash string) {
	t.Helper()
	options := &descriptorpb.MethodOptions{}
	proto.SetExtension(options, contractv1.E_Contract, &contractv1.Contract{Version: 1})
	set, err := proto.Marshal(&descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{
		protodesc.ToFileDescriptorProto(descriptorpb.File_google_protobuf_descriptor_proto),
		protodesc.ToFileDescriptorProto(contractv1.File_denden_contract_v1_contract_proto),
		{
			Name: proto.String("denden/a/v1/a.proto"), Package: proto.String("a"), Syntax: proto.String("proto3"),
			Dependency:  []string{"denden/contract/v1/contract.proto"},
			MessageType: []*descriptorpb.DescriptorProto{{Name: proto.String("Value")}},
			Service: []*descriptorpb.ServiceDescriptorProto{{
				Name: proto.String("S"),
				Method: []*descriptorpb.MethodDescriptorProto{{
					Name: proto.String("M"), Options: options,
					InputType: proto.String(".a.Value"), OutputType: proto.String(".a.Value"),
				}},
			}},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	shapes, hashes, err := contract.MissingLines(set, "", "")
	if err != nil || len(shapes) != 1 || len(hashes) != 1 {
		t.Fatalf("the lines are %q and %q, %v", shapes, hashes, err)
	}
	built := filepath.Join(t.TempDir(), "set")
	if err := os.WriteFile(built, set, 0o600); err != nil {
		t.Fatal(err)
	}
	return standIn(t, "cat '"+built+"'"), shapes[0], hashes[0]
}

// standIn is a buf that generates nothing, and runs a script to build.
func standIn(t *testing.T, build string) string {
	t.Helper()
	program := filepath.Join(t.TempDir(), "buf")
	if err := os.WriteFile(program, []byte("#!/bin/sh\n[ \"$1\" = build ] || exit 0\n"+build+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return program
}

func writing(t *testing.T, w develop.Writer, commit string, mayChange ...string) (*changev1.Patch, error) {
	t.Helper()
	request := asking(commit)
	request.MayChange = mayChange
	_, got, err := run(t, w, develop.WriteChange, &changev1.WriteChangeRequest{Request: request})
	return got, err
}

func adding() *editor {
	return &editor{script: "mkdir -p proto/denden/a/v1 && echo a contract >" + newContract, title: "Add it", explanation: "Because."}
}

func TestAProgramAddsTheLinesOfANewContract(t *testing.T) {
	t.Parallel()
	root, commit := repositoryWithLists(t)
	program, shape, hash := bufWithContract(t)
	w := develop.Writer{Editor: adding(), Generator: program, LocalRepositories: root}

	got, err := writing(t, w, commit, newContract, publishedFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"\n+# shapes\n+" + shape + "\n", "\n # published\n+" + hash + "\n"} {
		if !strings.Contains(got.Diff, want) {
			t.Errorf("the patch does not have %q:\n%s", want, got.Diff)
		}
	}

	// A request that does not name the published list.
	got, err = writing(t, w, commit, newContract)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Diff, "\n+"+shape+"\n") || strings.Contains(got.Diff, publishedFile) {
		t.Errorf("the patch is:\n%s", got.Diff)
	}
}

func TestAWriterThatAnswersGetsTheLinesToo(t *testing.T) {
	t.Parallel()
	root, commit := repositoryWithLists(t)
	program, shape, hash := bufWithContract(t)
	a := &answerer{answer: `{"title":"Add it","explanation":"Because.","edits":[{"path":"` + newContract +
		`","contents":"a contract\n","replace":null}],"need":null}`}

	got, err := writing(t, develop.Writer{Answerer: a, Generator: program, LocalRepositories: root}, commit,
		newContract, publishedFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Diff, "\n+"+shape+"\n") || !strings.Contains(got.Diff, "\n+"+hash+"\n") {
		t.Errorf("the patch is:\n%s", got.Diff)
	}
}

func TestNoLinesAreAddedForFilesThatAreNotRead(t *testing.T) {
	t.Parallel()
	root, commit := repositoryWithLists(t)

	// The contract files are wrong, which the check will say.
	wrong := filepath.Join(t.TempDir(), "buf")
	if err := os.WriteFile(wrong, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	got, err := writing(t, develop.Writer{Editor: adding(), Generator: wrong, LocalRepositories: root},
		commit, newContract, publishedFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got.Diff, shapesFile) || strings.Contains(got.Diff, publishedFile) {
		t.Errorf("the patch is:\n%s", got.Diff)
	}

	// The same files made code, so a build that fails now says nothing about them.
	_, err = writing(t, develop.Writer{Editor: adding(), Generator: standIn(t, "exit 1"), LocalRepositories: root},
		commit, newContract)
	if err == nil {
		t.Error("buf failed to build, and there is a patch")
	}

	_, err = writing(t, develop.Writer{Editor: adding(), Generator: standIn(t, "printf '\\377'"), LocalRepositories: root},
		commit, newContract)
	if err == nil {
		t.Error("what buf wrote is no set of files, and there is a patch")
	}
}
