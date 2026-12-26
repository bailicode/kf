package discovery

import (
	"fmt"
	"sort"
	"strings"

	"github.com/bailicode/kf/internal/syntax"
)

// ResolveResult returns the winning resource info and any conflict warning message.
type ResolveResult struct {
	Info    syntax.ResourceInfo
	Found   bool
	Warning string
}

// ResolveResource resolves a user resource token (name, <name>.<group>, singular, kind, or shortName)
// against discovered resources with deterministic conflict tie-breaking.
func ResolveResource(token string, resources []syntax.ResourceInfo) ResolveResult {
	raw := strings.TrimSpace(token)
	if raw == "" {
		return ResolveResult{}
	}
	norm := strings.ToLower(syntax.LegacyAlias(raw))

	// Exact "<name>.<group>" match wins unconditionally.
	if strings.Contains(norm, ".") {
		for _, r := range resources {
			if strings.ToLower(r.QualifiedName()) == norm {
				return ResolveResult{Info: r, Found: true}
			}
		}
	}

	var matches []syntax.ResourceInfo
	for _, r := range resources {
		if matchesToken(r, norm) {
			matches = append(matches, r)
		}
	}
	if len(matches) == 0 {
		return ResolveResult{}
	}
	if len(matches) == 1 {
		return ResolveResult{Info: matches[0], Found: true}
	}

	sort.SliceStable(matches, func(i, j int) bool {
		pi, pj := groupPriority(matches[i].Group), groupPriority(matches[j].Group)
		if pi != pj {
			return pi < pj
		}
		if matches[i].Group != matches[j].Group {
			return matches[i].Group < matches[j].Group
		}
		return matches[i].Name < matches[j].Name
	})

	var candidates []string
	for _, m := range matches {
		candidates = append(candidates, m.QualifiedName())
	}
	winner := matches[0]
	warn := fmt.Sprintf("⚠ resource %q matches multiple APIs (%s); using %s (specify full <name>.<group> to override)",
		raw, strings.Join(candidates, ", "), winner.QualifiedName())
	return ResolveResult{Info: winner, Found: true, Warning: warn}
}

func matchesToken(r syntax.ResourceInfo, norm string) bool {
	if strings.ToLower(r.Name) == norm ||
		strings.ToLower(r.SingularName) == norm ||
		strings.ToLower(r.Kind) == norm {
		return true
	}
	for _, sn := range r.ShortNames {
		if strings.ToLower(sn) == norm {
			return true
		}
	}
	return false
}

func groupPriority(group string) int {
	switch group {
	case "":
		return 0
	case "apps":
		return 1
	case "batch":
		return 2
	case "networking.k8s.io":
		return 3
	case "storage.k8s.io":
		return 4
	case "rbac.authorization.k8s.io":
		return 5
	case "autoscaling":
		return 6
	default:
		return 100
	}
}
