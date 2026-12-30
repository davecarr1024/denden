//go:build integration

package trouble_test

import (
	"testing"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/propose"
)

func TestACardSaysThatDendenStartedItAndTheBoxSaysItsOwn(t *testing.T) {
	t.Parallel()
	d := newDen(t)
	wish := propose.NewWishKey()
	d.fail(wish, "A wish.", "broke")
	d.look()
	card, _ := d.card()
	for id, kind := range map[string]string{wish: "box", card: "denden"} {
		got, err := d.tasks.TaskServiceClient.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
		if err != nil {
			t.Fatal(err)
		}
		if origin := got.Msg.Task.Origin; origin.GetKind() != kind || origin.GetLink() != "" {
			t.Errorf("%s has the origin {%v}, want %s", id, origin, kind)
		}
	}
}
