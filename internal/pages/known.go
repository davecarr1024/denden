package pages

import (
	"fmt"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protopath"
	"google.golang.org/protobuf/reflect/protorange"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/anypb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/internal/show"
	"github.com/davecarr1024/denden/internal/task"
)

// mostKnown is how many shapes of versions of knowledge and of things outside
// Denden, together, the map draws in each request, so that a task that names very
// many does not make the map unreadable.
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
	// Drawn says that it is within the limit, so that the map has a shape for it.
	Drawn bool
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

// findKnown finds the knowledge and the things outside Denden that the visible
// tasks of a request name, from what is recorded of its tasks alone. A hidden
// task only notes its versions, and which things it made. A task was given each
// version and thing that its complete input names. It stored each other version
// that its value names, if its contract permits that, and made each other thing
// that its value is the first to name. A value of a type that this program lacks
// names nothing. Only the first shapes, in the order of the tasks that name them,
// are drawn. The others are counted, and each task only notes which versions of
// them it was given or stored. One may be drawn at a later reading, and what was
// recorded before is not news.
func (r *request) findKnown() {
	seen := map[string]*known{}
	order := 0
	next := func() int { order++; return order - 1 }
	room := func() bool { return len(r.Known)+len(r.Things) < mostKnown }
	add := func(ref *knowledgev1.Ref, beside string, visible bool) *known {
		id := fmt.Sprintf("known:%s:%s@%d", r.ID, ref.Item, ref.Version)
		if !visible {
			return &known{Ref: ref, ID: id}
		}
		k, named := seen[id]
		if !named {
			k = &known{Ref: ref, ID: id}
			if room() {
				k.Drawn, k.Beside, k.Order = true, beside, next()
				r.Known = append(r.Known, k)
			} else {
				r.LeftOut++
			}
			seen[id] = k
		}
		return k
	}

	things := map[string]*thing{} // Nil for one that is left out.
	makers := map[string]*node{}
	// meet records that a task names a thing, in its value if made.
	meet := func(n *node, id string, found beyond, made bool) {
		t, named := things[id]
		if !named && n.Visible {
			if room() {
				t = &thing{beyond: found, ID: id, Beside: n, Maker: makers[id]}
				r.Things = append(r.Things, t)
			} else {
				r.ThingsLeftOut++
			}
			things[id] = t
		}
		if made && makers[id] == nil {
			makers[id] = n
			if t != nil {
				t.Maker, t.beyond = n, found
			}
		}
		if t != nil && !made && n.Visible {
			t.Users = append(t.Users, n)
		}
	}
	for _, n := range r.All {
		if n == r.Root && n.Visible {
			if found, ok := textThing(n); ok {
				meet(n, thingID(r.ID, "text", found.Key), found, false)
			}
		}
		given := map[*known]bool{}
		// join records once that the task was given or stored a version.
		join := func(k *known, lines *[]*known) {
			switch {
			case given[k]:
			case k.Drawn:
				*lines = append(*lines, k)
			default:
				n.Undrawn = append(n.Undrawn, k.ID)
			}
			given[k] = true
		}
		for _, ref := range refs(n.CompleteInput) {
			join(add(ref, task.Owner(n.Id), n.Visible), &n.Given)
		}
		input, _ := n.CompleteInput.UnmarshalNew() // Nil if there is none to read.
		had := map[string]bool{}
		thingsIn(r.ID, n.CompleteInput, input, func(id string, found beyond) {
			if !had[id] {
				had[id] = true
				meet(n, id, found, false)
			}
		})
		n.Order = next()
		if n.HandedOffTo != "" {
			continue // Its value is that of another task.
		}
		thingsIn(r.ID, n.Outcome.GetValue(), input, func(id string, found beyond) {
			if !had[id] {
				had[id] = true
				meet(n, id, found, true)
			}
		})
		if !show.MayStore(n.Task) {
			continue // Its value only repeats what it was told.
		}
		for _, ref := range refs(n.Outcome.GetValue()) {
			join(add(ref, n.Id, n.Visible), &n.Stored)
		}
	}
	for _, t := range r.Things {
		if t.Maker != nil && t.Maker.Visible {
			t.Beside = t.Maker
		}
		t.Beside.Things++
	}
}

// thingsIn calls found for each thing outside Denden that a value of a request
// names. The input is that of the task whose value or input it is.
func thingsIn(request string, value *anypb.Any, input proto.Message, found func(string, beyond)) {
	messagesIn(value, func(m protoreflect.Message) {
		sort := m.Descriptor().FullName()
		read := services[sort]
		if read == nil {
			return
		}
		if t, ok := read(m.Interface(), input); ok {
			found(thingID(request, string(sort), t.Key), t)
		}
	})
}

// messagesIn calls each for every message of a value, however deep it is.
func messagesIn(value *anypb.Any, each func(protoreflect.Message)) {
	message, err := value.UnmarshalNew()
	if err != nil {
		return
	}
	// The walk fails only if this function does.
	_ = protorange.Range(message.ProtoReflect(), func(at protopath.Values) error {
		if m, ok := at.Index(-1).Value.Interface().(protoreflect.Message); ok {
			each(m)
		}
		return nil
	})
}

// refs returns the knowledge that a value names, wherever it is in the value.
func refs(value *anypb.Any) []*knowledgev1.Ref {
	var found []*knowledgev1.Ref
	messagesIn(value, func(m protoreflect.Message) {
		if ref, ok := m.Interface().(*knowledgev1.Ref); ok && ref.Item != "" {
			found = append(found, ref)
		}
	})
	return found
}
