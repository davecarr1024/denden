package pages

import (
	"fmt"
	"strings"

	"google.golang.org/protobuf/reflect/protopath"
	"google.golang.org/protobuf/reflect/protorange"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/anypb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/internal/show"
	"github.com/davecarr1024/denden/internal/task"
)

// mostKnown is how many versions of knowledge the map draws in each request, so
// that a task that names very many does not make the map unreadable.
const mostKnown = 20

// known is a version of a knowledge item that tasks of a request name.
type known struct {
	*knowledgev1.Ref
	// ID is not that of any task, because no task has a colon in its own.
	ID string
	// Beside is the task that it stands to the right of, if there is one: the one
	// that stored it, or the owner of the first that was given it.
	Beside string
	// Order is its place among the tasks and items of the request.
	Order int
}

// Kind is the first part of the name of the item, which tells apart what is known
// about the same thing, such as facts and claims.
func (k *known) Kind() string {
	kind, _, _ := strings.Cut(k.Item, "/")
	if kind == k.Item {
		return ""
	}
	return kind
}

// findKnown finds the knowledge that a request names, from what is recorded of
// its tasks alone. A task was given each version that its complete input names.
// It stored each other version that its value names, if its contract permits
// that. A value of a type that this program lacks names nothing. Only the first
// versions, in the order of the tasks that name them, are kept. The others are
// counted, and no task is said to have been given or to have stored them.
func (r *request) findKnown() {
	seen := map[string]*known{}
	order := 0
	next := func() int { order++; return order - 1 }
	add := func(ref *knowledgev1.Ref, beside string) *known {
		id := fmt.Sprintf("known:%s:%s@%d", r.ID, ref.Item, ref.Version)
		k, named := seen[id]
		if !named {
			if len(r.Known) < mostKnown {
				k = &known{Ref: ref, ID: id, Beside: beside, Order: next()}
				r.Known = append(r.Known, k)
			} else {
				r.LeftOut++
			}
			seen[id] = k // Nil for one that is left out.
		}
		return k
	}
	for _, n := range r.All {
		given := map[*known]bool{}
		for _, ref := range refs(n.CompleteInput) {
			k := add(ref, task.Owner(n.Id))
			if k != nil && !given[k] {
				n.Given = append(n.Given, k)
			}
			given[k] = true
		}
		n.Order = next()
		if n.HandedOffTo != "" || !show.MayStore(n.Task) {
			continue // Its value is that of another task, or only repeats what it was told.
		}
		for _, ref := range refs(n.Outcome.GetValue()) {
			k := add(ref, n.Id)
			if k != nil && !given[k] {
				n.Stored = append(n.Stored, k)
			}
			given[k] = true
		}
	}
}

// refs returns the knowledge that a value names, wherever it is in the value.
func refs(value *anypb.Any) []*knowledgev1.Ref {
	message, err := value.UnmarshalNew()
	if err != nil {
		return nil
	}
	var found []*knowledgev1.Ref
	// The walk fails only if this function does.
	_ = protorange.Range(message.ProtoReflect(), func(at protopath.Values) error {
		if m, ok := at.Index(-1).Value.Interface().(protoreflect.Message); ok {
			if ref, ok := m.Interface().(*knowledgev1.Ref); ok && ref.Item != "" {
				found = append(found, ref)
			}
		}
		return nil
	})
	return found
}
