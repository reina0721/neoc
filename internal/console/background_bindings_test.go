package console

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/neoc/internal/assembly"
	module "github.com/reina0721/neoc/internal/console/modules"
	"github.com/reina0721/neoc/pkg/extension"
	"github.com/reina0721/neoc/pkg/messaging"
	"github.com/reina0721/neoc/pkg/schedule"
)

func TestBackgroundBindingOwnershipRequiresEnabledDeclarations(t *testing.T) {
	const (
		taskID  = "orders.reconcile"
		routeID = "orders.events"
	)
	catalog, err := assembly.NewCatalog([]assembly.Module{
		{Module: extension.Module{ID: "orders"}, ScheduleTasks: []string{taskID}, MessageRoutes: []string{routeID}},
		{Module: extension.Module{ID: "reports"}},
		{Module: extension.Module{ID: "settings"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	trigger, err := schedule.FixedDelay(time.Minute, 0)
	if err != nil {
		t.Fatal(err)
	}
	task, err := schedule.Bind(schedule.Spec{
		ID: taskID, Trigger: trigger, Coordination: schedule.Local(), Concurrency: schedule.SerialSkip(),
	}, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	contract, err := messaging.DefineContract(messaging.ContractSpec{
		ID: "orders.created", Version: 1, ContentType: "application/json",
		MaxPayloadBytes: 1024, Fingerprint: "sha256:orders-created",
	})
	if err != nil {
		t.Fatal(err)
	}
	delivery, err := messaging.NewDeliveryPolicy(3, time.Second, 2*time.Second, time.Minute, messaging.DeadLetterRequired)
	if err != nil {
		t.Fatal(err)
	}
	concurrency, err := messaging.NewConcurrencyPolicy(1, 1)
	if err != nil {
		t.Fatal(err)
	}
	consumer := func(id messaging.ConsumerID) messaging.Contribution {
		t.Helper()
		binding, err := messaging.BindConsumer(messaging.ConsumerSpec{
			ID: id, Contract: contract.Ref(), Route: routeID, Delivery: delivery,
			Concurrency: concurrency, Importance: messaging.ImportanceRequired,
		}, func(context.Context, messaging.Message) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		return messaging.Contribute([]messaging.Contract{contract}, nil, []messaging.ConsumerBinding{binding})
	}
	owner := module.Contribution{
		ID: "orders", Schedules: []schedule.Binding{task}, Messages: consumer("orders.reader"),
	}
	shared := module.Contribution{ID: "reports", Messages: consumer("reports.reader")}
	withoutRoute := owner
	withoutRoute.Messages = messaging.Contribution{}
	withoutSchedule := owner
	withoutSchedule.Schedules = nil

	for _, test := range []struct {
		name          string
		contributions []module.Contribution
		want          string
	}{
		{name: "consumer-only owner shares route", contributions: []module.Contribution{owner, shared}},
		{name: "missing owner contribution", want: "declares background bindings without a runtime contribution"},
		{name: "missing owned task", contributions: []module.Contribution{withoutSchedule}, want: taskID},
		{name: "missing owned route", contributions: []module.Contribution{withoutRoute}, want: routeID},
		{name: "other module cannot replace owning binding", contributions: []module.Contribution{shared, withoutRoute}, want: routeID},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := validateBackgroundBindings(catalog, catalog.All(), test.contributions)
			if test.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("validateBackgroundBindings() error = %v, want %q", err, test.want)
			}
		})
	}
}
