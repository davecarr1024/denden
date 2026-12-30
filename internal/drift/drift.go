// Package drift finds where a written record of projects no longer matches the
// projects themselves. It is the first real use of Denden's tasks.
package drift

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	driftv1 "github.com/davecarr1024/denden/gen/denden/drift/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	version = "v1"

	maxKinds   = 5
	maxExcerpt = 4000 // bytes
	maxClaim   = 1000 // bytes

	// knowledgeDelay is how long a task waits before it asks Knowledge again.
	knowledgeDelay = 30 * time.Second
)

// The contracts of status drift.
var (
	CheckDrift    = contract.Must[*driftv1.CheckDriftRequest, *driftv1.Report]("denden.drift.v1.DriftService.CheckDrift")
	ExtractFacts  = contract.Must[*driftv1.ExtractFactsRequest, *driftv1.Facts]("denden.drift.v1.DriftService.ExtractFacts")
	ExtractClaims = contract.Must[*driftv1.ExtractClaimsRequest, *driftv1.Claims]("denden.drift.v1.DriftService.ExtractClaims")
	Compare       = contract.Must[*driftv1.CompareRequest, *driftv1.Findings]("denden.drift.v1.DriftService.Compare").
			Promising(func(in *driftv1.CompareRequest, out *driftv1.Findings) error {
			return quoting(in.Claims.GetClaims(), in.Facts, out)
		})
	Judge = contract.Must[*driftv1.JudgeRequest, *driftv1.Findings]("denden.drift.v1.DriftService.Judge").
		Promising(func(in *driftv1.JudgeRequest, out *driftv1.Findings) error {
			return quoting(in.Claims, []*driftv1.Facts{in.Facts}, out)
		})
	Choose      = contract.Must[*driftv1.ChooseRequest, *driftv1.Choice]("denden.drift.v1.DriftService.Choose").Promising(choosing)
	Remember    = contract.Must[*driftv1.RememberRequest, *driftv1.Remembered]("denden.drift.v1.DriftService.Remember")
	WriteReport = contract.Must[*driftv1.WriteReportRequest, *driftv1.Report]("denden.drift.v1.DriftService.WriteReport")
)

// Implementations returns a way to fulfil every contract that needs neither a
// person nor a choice of method, which leaves out Choose, Compare, and Judge.
func Implementations(github GitHub, knowledge knowledgev1connect.KnowledgeServiceClient) []work.Implementation {
	return []work.Implementation{
		work.Implement(CheckDrift, "plan", version, checkDrift),
		work.Implement(ExtractFacts, "archive", version, github.extractFacts),
		work.Implement(ExtractClaims, "archive", version, github.extractClaims),
		work.Implement(Remember, "knowledge", version, store{knowledge}.remember),
		work.Implement(WriteReport, "markdown", version, writeReport),
	}
}

// PublicGitHub reads repositories from github.com.
func PublicGitHub() GitHub {
	return GitHub{
		Client: &http.Client{Timeout: time.Minute}, Archives: "https://codeload.github.com", API: "https://api.github.com",
		MaxBytes: 1 << 30, MaxFiles: 200_000,
	}
}

// checkDrift plans the work and hands off to its last step, so nothing has to
// stay alive while a person decides.
func checkDrift(ctx context.Context, t *work.Task, in *driftv1.CheckDriftRequest) (work.Result[*driftv1.Report], error) {
	p := work.NewPlan(ctx, t)
	if len(in.Projects) == 0 {
		p.Err = &work.Failure{Reason: taskv1.Reason_REASON_INVALID_INPUT, Explanation: "there are no projects to check"}
	}
	var names []string
	var evidence []work.Binding
	for i, project := range in.Projects {
		names = append(names, project.Name)
		facts := work.Step(p, fmt.Sprintf("facts-%d", i+1), ExtractFacts, &driftv1.ExtractFactsRequest{Repository: project})
		evidence = append(evidence, work.Bind("facts", facts))
	}
	claims := work.Step(p, "claims", ExtractClaims, &driftv1.ExtractClaimsRequest{Record: in.Record, Projects: names})
	evidence = append(evidence, work.Bind("claims", claims))

	remembered := work.Step(p, "remember", Remember, &driftv1.RememberRequest{}, evidence...)
	findings := work.Step(p, "compare", Compare, &driftv1.CompareRequest{}, evidence...)
	choice := work.Step(p, "choose", Choose, &driftv1.ChooseRequest{}, work.Bind("findings", findings))
	report := work.Step(p, "report", WriteReport, &driftv1.WriteReportRequest{},
		work.Bind("findings", findings), work.Bind("choice", choice), work.Bind("evidence", remembered),
		work.Bind("claims", claims))
	return work.HandOff(report, p.Err)
}

// statusDocuments are the files in which a project describes its own status.
var statusDocuments = []string{"README.md", "AGENTS.md", "docs/roadmap.md", "docs/status.md", "status.md"}

func (g GitHub) extractFacts(ctx context.Context, _ *work.Task, in *driftv1.ExtractFactsRequest) (work.Result[*driftv1.Facts], error) {
	found, err := g.read(ctx, in.Repository, func(name string) bool { return slices.Contains(statusDocuments, name) })
	if err != nil {
		return work.Result[*driftv1.Facts]{}, err
	}
	facts := &driftv1.Facts{
		Repository: in.Repository, CommittedAt: timestamppb.New(found.committedAt), Files: found.files, TestFiles: found.testFiles,
	}
	kinds := found.kinds
	for _, extension := range slices.SortedFunc(maps.Keys(kinds), func(a, b string) int {
		return cmp.Or(cmp.Compare(kinds[b], kinds[a]), cmp.Compare(a, b))
	}) {
		if len(facts.Kinds) < maxKinds {
			facts.Kinds = append(facts.Kinds, &driftv1.FileKind{Extension: extension, Files: kinds[extension]})
		}
	}
	for _, name := range statusDocuments {
		if text := found.documents[name]; text != "" {
			facts.Documents = append(facts.Documents, &driftv1.Excerpt{Path: name, Text: shorten(text, maxExcerpt)})
		}
	}
	return work.Return(facts)
}

var testFile = regexp.MustCompile(`(^|/)tests?/|(^|/)test_[^/]*$|[._]tests?\.[a-z]+$`)

// recordFile is where a record describes its projects.
const recordFile = "projects.md"

func (g GitHub) extractClaims(ctx context.Context, _ *work.Task, in *driftv1.ExtractClaimsRequest) (work.Result[*driftv1.Claims], error) {
	found, err := g.read(ctx, in.Record, func(name string) bool { return name == recordFile })
	if err != nil {
		return work.Result[*driftv1.Claims]{}, err
	}
	if found.shortened {
		return work.Result[*driftv1.Claims]{}, &work.Failure{
			Reason:      taskv1.Reason_REASON_NOT_POSSIBLE,
			Explanation: fmt.Sprintf("%s of %s is longer than %d bytes", recordFile, in.Record.Name, maxDocument),
		}
	}
	text, ok := found.documents[recordFile]
	if !ok {
		return work.Result[*driftv1.Claims]{}, &work.Failure{
			Reason:      taskv1.Reason_REASON_NOT_POSSIBLE,
			Explanation: fmt.Sprintf("%s is not a record of projects: it has no %s", in.Record.Name, recordFile),
		}
	}
	claims, record := &driftv1.Claims{Record: in.Record}, blocks(text)
	for _, project := range in.Projects {
		about := claimsAbout(project, recordFile, record)
		if len(about) == 0 {
			claims.Unmentioned = append(claims.Unmentioned, project)
		}
		claims.Claims = append(claims.Claims, about...)
	}
	return work.Return(claims)
}

// claimsAbout returns the paragraphs and list items that mention a project,
// either themselves or in the heading right above them.
func claimsAbout(project, file string, record []block) []*driftv1.Claim {
	_, short, _ := strings.Cut(project, "/")
	words := strings.FieldsFunc(regexp.QuoteMeta(short), func(r rune) bool { return r == '_' || r == '-' || r == ' ' })
	mention := regexp.MustCompile(`(?i)(^|[^a-z0-9])` + strings.Join(words, `[\s_-]*`) + `($|[^a-z0-9])`)
	var claims []*driftv1.Claim
	heading := ""
	for _, block := range record {
		if strings.HasPrefix(block.text, "#") {
			heading = strings.TrimSpace(strings.TrimLeft(block.text, "#"))
			continue
		}
		if mention.MatchString(block.text) || mention.MatchString(heading) {
			claims = append(claims, &driftv1.Claim{
				Project: project, Path: file, Line: int32(block.line), Heading: heading, Text: shorten(block.text, maxClaim),
			})
		}
	}
	return claims
}

type block struct {
	line int
	text string
}

// blocks splits Markdown into headings, list items, table rows, and paragraphs,
// each on one line.
func blocks(text string) []block {
	var all []block
	var lines []string // of the last block
	finish := func() {
		if len(lines) > 0 {
			all[len(all)-1].text, lines = strings.Join(lines, " "), nil
		}
	}
	open := false // whether the next line continues the last block
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		starts := strings.HasPrefix(line, "#") || strings.HasPrefix(line, "|") ||
			strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ")
		switch {
		case line == "":
			open = false
		case open && !starts:
			lines = append(lines, line)
		default:
			finish()
			all, lines = append(all, block{line: i + 1}), []string{line}
			open = !strings.HasPrefix(line, "#")
		}
	}
	finish()
	return all
}

func shorten(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return strings.ToValidUTF8(text[:limit], "") + " [...]"
}

type store struct {
	client knowledgev1connect.KnowledgeServiceClient
}

func (s store) remember(ctx context.Context, _ *work.Task, in *driftv1.RememberRequest) (work.Result[*driftv1.Remembered], error) {
	remembered := &driftv1.Remembered{}
	save := func(item string, value proto.Message, from *driftv1.Repository) error {
		ref, err := s.save(ctx, item, value, from)
		// An outage is no fault of the task, so it costs no attempt.
		if code := connect.CodeOf(err); code == connect.CodeUnavailable || code == connect.CodeDeadlineExceeded {
			// A message can name an address, which can hold a password. A URL or
			// a connection setting has one of these signs, and such a message is
			// left out.
			why := code.String()
			var answer *connect.Error
			if errors.As(err, &answer) && !strings.ContainsAny(answer.Message(), "/@=") {
				why += ": " + answer.Message()
			}
			return &work.Postponement{Delay: knowledgeDelay, WaitingFor: "Knowledge to answer (" + why + ")"}
		}
		if err == nil {
			remembered.Refs = append(remembered.Refs, ref)
		}
		return err
	}
	for _, facts := range in.Facts {
		if err := save("facts/"+itemName(facts.Repository), facts, facts.Repository); err != nil {
			return work.Result[*driftv1.Remembered]{}, err
		}
	}
	if err := save("claims/"+itemName(in.Claims.GetRecord()), in.Claims, in.Claims.GetRecord()); err != nil {
		return work.Result[*driftv1.Remembered]{}, err
	}
	return work.Return(remembered)
}

// itemName makes the name of a repository usable in the name of an item.
func itemName(r *driftv1.Repository) string { return strings.ToLower(r.GetName()) }

// save adds a version to an item, unless one already says the same. So a task
// that is tried again, or a check of an older commit, never makes old facts the
// latest once more. If another writer gets in between, the attempt breaks and
// the task is tried again.
func (s store) save(ctx context.Context, item string, value proto.Message, from *driftv1.Repository) (*knowledgev1.Ref, error) {
	packed, packErr := anypb.New(value)
	found, err := s.client.GetVersion(ctx, connect.NewRequest(&knowledgev1.GetVersionRequest{Item: item}))
	if connect.CodeOf(err) == connect.CodeNotFound {
		found, err = connect.NewResponse(&knowledgev1.GetVersionResponse{}), nil
	}
	if err := errors.Join(packErr, err); err != nil {
		return nil, fmt.Errorf("remember %s: %w", item, err)
	}
	latest := found.Msg.Version
	for v := latest; v != nil; {
		if stored, err := v.Value.UnmarshalNew(); err == nil && proto.Equal(stored, value) {
			return v.Ref, nil
		}
		if v.Ref.Version == 1 {
			break
		}
		older, err := s.client.GetVersion(ctx, connect.NewRequest(&knowledgev1.GetVersionRequest{Item: item, Version: v.Ref.Version - 1}))
		if err != nil {
			return nil, fmt.Errorf("remember %s: %w", item, err)
		}
		v = older.Msg.Version
	}
	put, err := s.client.PutVersion(ctx, connect.NewRequest(&knowledgev1.PutVersionRequest{
		Item: item, Replaces: latest.GetRef().GetVersion(), Value: packed,
		Source: &knowledgev1.Source{Uri: "https://github.com/" + from.Name, Revision: from.Commit},
	}))
	if err != nil {
		return nil, fmt.Errorf("remember %s: %w", item, err)
	}
	return put.Msg.Ref, nil
}

// OneLine keeps a quoted text on its own line, so that it cannot pass for
// another part of what a person reads.
func OneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// Quote writes a claim with where it stands. The heading is often what gives a
// claim its meaning, such as a table row under "Future Designs".
func Quote(c *driftv1.Claim) string {
	return fmt.Sprintf("%s (%s, line %d, under %q)", OneLine(c.GetText()), OneLine(c.GetPath()), c.GetLine(), OneLine(c.GetHeading()))
}

func writeReport(_ context.Context, _ *work.Task, in *driftv1.WriteReportRequest) (work.Result[*driftv1.Report], error) {
	var b strings.Builder
	b.WriteString("# Status Drift\n\n")
	accepted := slices.Compact(slices.Sorted(slices.Values(in.Choice.GetAccepted())))
	findings := in.Findings.GetFindings()
	switch {
	case len(findings) == 0:
		b.WriteString("Nothing in the record was found to contradict the projects.\n\n")
	case len(accepted) == 0:
		fmt.Fprintf(&b, "Of the possible contradictions, %d in all, none was accepted.\n\n", len(findings))
	}
	if missing := in.Claims.GetUnmentioned(); len(missing) > 0 {
		fmt.Fprintf(&b, "The record does not mention: %s.\n\n", strings.Join(missing, ", "))
	}
	for _, position := range accepted {
		if position < 1 || int(position) > len(findings) {
			return work.Result[*driftv1.Report]{}, &work.Failure{
				Reason:      taskv1.Reason_REASON_INVALID_INPUT,
				Explanation: fmt.Sprintf("finding %d was chosen, but there are %d", position, len(findings)),
			}
		}
		f := findings[position-1]
		fmt.Fprintf(&b, "## %s\n\n- **Claim:** %s\n- **Fact:** %s\n\n", OneLine(f.Project), Quote(f.Claim), OneLine(f.Contradiction))
	}
	if refs := in.Evidence.GetRefs(); len(refs) > 0 {
		b.WriteString("## Evidence\n\n")
		for _, ref := range refs {
			fmt.Fprintf(&b, "- %s, version %d\n", ref.Item, ref.Version)
		}
	}
	return work.Return(&driftv1.Report{Text: strings.TrimSpace(b.String()) + "\n"})
}
