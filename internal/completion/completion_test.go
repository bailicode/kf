package completion

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/bailicode/kf/internal/config"
	"github.com/bailicode/kf/internal/discovery"
	"github.com/bailicode/kf/internal/syntax"
)

func TestActionsForResourceTrimming(t *testing.T) {
	t.Parallel()

	cm := syntax.ResourceInfo{Group: "", Name: "configmaps", Namespaced: true, Verbs: []string{"get", "list", "update", "delete"}}
	cmActs := ActionsForResource(cm)
	if slices.Contains(cmActs, "exec") || slices.Contains(cmActs, "logs") || slices.Contains(cmActs, "restart") {
		t.Fatalf("configmaps should not offer exec/logs/restart, got: %v", cmActs)
	}

	ev := syntax.ResourceInfo{Group: "", Name: "events", Namespaced: true, Verbs: []string{"get", "list", "watch"}}
	evActs := ActionsForResource(ev)
	if slices.Contains(evActs, "edit") || slices.Contains(evActs, "del") {
		t.Fatalf("read-only events should not offer edit/del, got: %v", evActs)
	}

	dep := syntax.ResourceInfo{Group: "apps", Name: "deployments", Namespaced: true, Verbs: []string{"get", "list", "update", "delete"}}
	depActs := ActionsForResource(dep)
	if !slices.Contains(depActs, "restart") || !slices.Contains(depActs, "logs") || slices.Contains(depActs, "exec") {
		t.Fatalf("deployments should offer restart+logs without exec, got: %v", depActs)
	}

	po := syntax.ResourceInfo{Group: "", Name: "pods", Namespaced: true, Verbs: []string{"get", "list", "delete"}}
	poActs := ActionsForResource(po)
	if !slices.Contains(poActs, "exec") || !slices.Contains(poActs, "logs") || slices.Contains(poActs, "restart") {
		t.Fatalf("pods should offer exec+logs without restart, got: %v", poActs)
	}
}

func TestCompleteCRDAndTimeoutCircuitBreaker(t *testing.T) {
	t.Parallel()

	store := discovery.NewStore(t.TempDir())
	rt := config.Runtime{
		Context:        "dev",
		APIServer:      "https://127.0.0.1:6443",
		Namespace:      "default",
		DiscoveryTTL:   time.Minute,
		ObjectCacheTTL: time.Minute,
	}
	ck := discovery.ClusterKey(rt.APIServer, rt.Context)
	_ = store.SaveDiscovery(discovery.CacheSnapshot{
		ClusterKey: ck,
		Protocol:   discovery.ProtocolAggregatedV2,
		FetchedAt:  time.Now().UTC(),
		Resources: []syntax.ResourceInfo{
			{Group: "example.io", Version: "v1", Name: "widgets", ShortNames: []string{"wg"}, Namespaced: true, Verbs: []string{"get", "list"}},
		},
	})

	p := Provider{Store: store, Runtime: rt, HardLimit: 80 * time.Millisecond}

	// Position 1 includes discovered CRD and its shortName.
	pos1, _ := p.Complete(context.Background(), nil, "w")
	if !slices.Contains(pos1, "widgets") || !slices.Contains(pos1, "wg") {
		t.Fatalf("expected widgets and wg in pos1 completion, got: %v", pos1)
	}

	// Position 2 respects hard timeout when API hangs.
	slow := Provider{
		Store:     store,
		Runtime:   rt,
		HardLimit: 50 * time.Millisecond,
		Lister: func(ctx context.Context, _ syntax.ResourceInfo, _ string) ([]string, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}
	start := time.Now()
	pos2, _ := slow.Complete(context.Background(), []string{"wg"}, "")
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("completion timeout breaker took too long: %v", elapsed)
	}
	if !slices.Contains(pos2, "wide") || !slices.Contains(pos2, "watch") {
		t.Fatalf("expected fallback list modifiers on timeout, got: %v", pos2)
	}

	// Position 3 trims actions based on CRD verbs (read-only).
	pos3, _ := p.Complete(context.Background(), []string{"wg", "my-widget"}, "")
	if slices.Contains(pos3, "edit") || slices.Contains(pos3, "del") || slices.Contains(pos3, "exec") {
		t.Fatalf("read-only CRD should not suggest mutating/exec actions, got: %v", pos3)
	}
}
