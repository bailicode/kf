// Package completion provides sub-100ms dynamic shell completion backed by XDG discovery and short-TTL object caches.
package completion

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/bailicode/kf/internal/config"
	"github.com/bailicode/kf/internal/discovery"
	"github.com/bailicode/kf/internal/syntax"
	"github.com/spf13/cobra"
)

// ObjectLister fetches live object names within a hard timeout when cache misses.
type ObjectLister func(ctx context.Context, res syntax.ResourceInfo, namespace string) ([]string, error)

// Provider supplies completion candidates for the 3-part postfix grammar.
type Provider struct {
	Store     *discovery.Store
	Runtime   config.Runtime
	Lister    ObjectLister
	HardLimit time.Duration
}

// Complete computes completion suggestions for positional arguments.
func (p Provider) Complete(ctx context.Context, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if p.HardLimit <= 0 {
		p.HardLimit = 300 * time.Millisecond
	}

	resources := p.loadResources()

	switch len(args) {
	case 0:
		// Position 1: special commands + resource names & shortNames (zero network).
		var items []string
		items = append(items, syntax.SpecialCommands()...)
		for _, r := range resources {
			items = append(items, r.Name)
			items = append(items, r.ShortNames...)
		}
		return filterPrefix(dedupeSort(items), toComplete), cobra.ShellCompDirectiveNoFileComp

	case 1:
		first := strings.ToLower(args[0])
		switch first {
		case "cache":
			return filterPrefix([]string{"refresh", "clear", "info"}, toComplete), cobra.ShellCompDirectiveNoFileComp
		case "completion":
			return filterPrefix([]string{"bash", "zsh", "fish"}, toComplete), cobra.ShellCompDirectiveNoFileComp
		case "apply", "p":
			return nil, cobra.ShellCompDirectiveDefault
		}

		res := discovery.ResolveResource(args[0], resources)
		if !res.Found {
			if b, ok := syntax.LookupBuiltin(args[0]); ok {
				res = discovery.ResolveResult{Info: b, Found: true}
			}
		}
		if first == "exec" || first == "e" {
			res = discovery.ResolveResult{Info: mustBuiltin("pods"), Found: true}
		} else if first == "x" || first == "node-debug" {
			res = discovery.ResolveResult{Info: mustBuiltin("nodes"), Found: true}
		}
		if !res.Found {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}

		items := p.loadObjects(ctx, res.Info)
		if first != "exec" && first != "e" && first != "x" && first != "node-debug" {
			items = append(items, "wide", "watch")
		}
		return filterPrefix(dedupeSort(items), toComplete), cobra.ShellCompDirectiveNoFileComp

	case 2:
		res := discovery.ResolveResource(args[0], resources)
		if !res.Found {
			if b, ok := syntax.LookupBuiltin(args[0]); ok {
				res = discovery.ResolveResult{Info: b, Found: true}
			}
		}
		if !res.Found {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		actions := ActionsForResource(res.Info)
		return filterPrefix(actions, toComplete), cobra.ShellCompDirectiveNoFileComp

	default:
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
}

// ActionsForResource returns valid postfix action tokens tailored to resource type and RBAC verbs.
func ActionsForResource(res syntax.ResourceInfo) []string {
	verbSet := make(map[string]bool, len(res.Verbs))
	for _, v := range res.Verbs {
		verbSet[strings.ToLower(v)] = true
	}
	hasVerbs := len(verbSet) > 0

	actions := []string{"ls", "w", "ww", "desc", "yaml", "json", "like"}

	isPod := res.Group == "" && res.Name == "pods"
	isWorkload := res.Group == "apps" && (res.Name == "deployments" || res.Name == "daemonsets" || res.Name == "statefulsets")
	isJob := res.Group == "batch" && res.Name == "jobs"

	if isPod || isWorkload || isJob {
		actions = append(actions, "logs", "tail", "tailf")
	}
	if isPod {
		actions = append(actions, "exec")
	}
	if isWorkload {
		actions = append(actions, "restart")
	}
	if !hasVerbs || verbSet["update"] || verbSet["patch"] {
		actions = append(actions, "edit")
	}
	if (!hasVerbs || verbSet["delete"]) && res.Name != "nodes" {
		actions = append(actions, "del", "rm")
	}
	return actions
}

func (p Provider) loadResources() []syntax.ResourceInfo {
	if p.Store != nil {
		ck := discovery.ClusterKey(p.Runtime.APIServer, p.Runtime.Context)
		if snap, _ := p.Store.LoadDiscovery(ck, p.Runtime.DiscoveryTTL); snap != nil && len(snap.Resources) > 0 {
			return snap.Resources
		}
	}
	return syntax.BuiltinResources()
}

func (p Provider) loadObjects(ctx context.Context, res syntax.ResourceInfo) []string {
	ck := discovery.ClusterKey(p.Runtime.APIServer, p.Runtime.Context)
	ns := p.Runtime.Namespace
	if !res.Namespaced {
		ns = ""
	}
	objKey := discovery.ObjectCacheKey(ck, ns, res.QualifiedName())

	if p.Store != nil {
		if oc, fresh := p.Store.LoadObjects(objKey, p.Runtime.ObjectCacheTTL); oc != nil && fresh {
			return oc.Names
		}
	}
	if p.Lister == nil {
		return nil
	}

	tCtx, cancel := context.WithTimeout(ctx, p.HardLimit)
	defer cancel()
	names, err := p.Lister(tCtx, res, ns)
	if err != nil {
		return nil
	}
	if p.Store != nil {
		_ = p.Store.SaveObjects(objKey, names)
	}
	return names
}

func mustBuiltin(name string) syntax.ResourceInfo {
	r, _ := syntax.LookupBuiltin(name)
	return r
}

func dedupeSort(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, it := range items {
		if it == "" {
			continue
		}
		if _, ok := seen[it]; ok {
			continue
		}
		seen[it] = struct{}{}
		out = append(out, it)
	}
	sort.Strings(out)
	return out
}

func filterPrefix(items []string, prefix string) []string {
	if prefix == "" {
		return items
	}
	pLower := strings.ToLower(prefix)
	var out []string
	for _, it := range items {
		if strings.HasPrefix(strings.ToLower(it), pLower) {
			out = append(out, it)
		}
	}
	return out
}
