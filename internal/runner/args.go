package runner

import (
	"fmt"
	"strconv"

	"github.com/bailicode/kf/internal/syntax"
)

// ContextFlags holds global kubectl scoping flags prepended before the verb.
type ContextFlags struct {
	Kubeconfig    string
	Context       string
	Namespace     string
	AllNamespaces bool
	Namespaced    bool
}

// ScopeArgs builds root-level kubectl scoping flags (--kubeconfig, --context, -n).
// Subcommand-level -A (--all-namespaces) is appended after the verb by callers so kubectl
// never misparses preceding flags as plugin-dispatch flags.
func ScopeArgs(sc ContextFlags) []string {
	var args []string
	if sc.Kubeconfig != "" {
		args = append(args, "--kubeconfig", sc.Kubeconfig)
	}
	if sc.Context != "" {
		args = append(args, "--context", sc.Context)
	}
	if sc.Namespaced && !sc.AllNamespaces && sc.Namespace != "" {
		args = append(args, "-n", sc.Namespace)
	}
	return args
}

// BuildResourceArgs translates a normalized resource command and resolved resource name into kubectl args.
func BuildResourceArgs(sc ContextFlags, resourceName, target string, action syntax.Action, logs *syntax.LogsSpec, container string, rawArgs []string) ([]string, error) {
	args := ScopeArgs(sc)
	allNS := sc.Namespaced && sc.AllNamespaces

	switch action {
	case syntax.ActionList:
		args = append(args, "get", resourceName)
		if target != "" {
			args = append(args, target)
		}
		if allNS {
			args = append(args, "-A")
		}
	case syntax.ActionWide:
		args = append(args, "get", resourceName)
		if target != "" {
			args = append(args, target)
		}
		if allNS {
			args = append(args, "-A")
		}
		args = append(args, "-o", "wide")
	case syntax.ActionWatch:
		args = append(args, "get", resourceName)
		if target != "" {
			args = append(args, target)
		}
		if allNS {
			args = append(args, "-A")
		}
		args = append(args, "-w")
	case syntax.ActionLike:
		args = append(args, "get", resourceName)
		if allNS {
			args = append(args, "-A")
		}
	case syntax.ActionDescribe:
		args = append(args, "describe", resourceName)
		if target != "" {
			args = append(args, target)
		}
		if allNS {
			args = append(args, "-A")
		}
	case syntax.ActionYAML:
		args = append(args, "get", resourceName)
		if target != "" {
			args = append(args, target)
		}
		if allNS {
			args = append(args, "-A")
		}
		args = append(args, "-o", "yaml")
	case syntax.ActionJSON:
		args = append(args, "get", resourceName)
		if target != "" {
			args = append(args, target)
		}
		if allNS {
			args = append(args, "-A")
		}
		args = append(args, "-o", "json")
	case syntax.ActionLogs, syntax.ActionTail, syntax.ActionTailf:
		if target == "" {
			return nil, fmt.Errorf("action %s requires a target name", action)
		}
		args = append(args, "logs")
		if logs != nil {
			if logs.Previous {
				args = append(args, "-p")
			}
			if logs.Follow {
				args = append(args, "-f")
			}
			if logs.HasTail {
				args = append(args, "--tail="+strconv.Itoa(logs.TailLines))
			}
			if logs.Timestamps {
				args = append(args, "--timestamps")
			}
			if logs.AllContainers {
				args = append(args, "--all-containers")
			}
			if logs.Prefix {
				args = append(args, "--prefix")
			}
			if logs.Since != "" {
				args = append(args, "--since="+logs.Since)
			}
			if logs.Container != "" {
				args = append(args, "-c", logs.Container)
			}
			args = append(args, logs.ExtraFlags...)
		}
		if resourceName == "pods" || resourceName == "" {
			args = append(args, target)
		} else {
			args = append(args, resourceName+"/"+target)
		}
	case syntax.ActionExec:
		if target == "" {
			return nil, fmt.Errorf("exec requires a pod target")
		}
		args = append(args, "exec", "-it")
		if container != "" {
			args = append(args, "-c", container)
		}
		if resourceName == "pods" || resourceName == "" {
			args = append(args, target)
		} else {
			args = append(args, resourceName+"/"+target)
		}
		args = append(args, "--")
		if len(rawArgs) > 0 {
			args = append(args, rawArgs...)
		} else {
			args = append(args, "/bin/bash")
		}
		return args, nil
	case syntax.ActionEdit:
		if target == "" {
			return nil, fmt.Errorf("edit requires a target name")
		}
		args = append(args, "edit", resourceName, target)
	case syntax.ActionRestart:
		if target == "" {
			return nil, fmt.Errorf("restart requires a target name")
		}
		args = append(args, "rollout", "restart", resourceName, target)
	case syntax.ActionDelete:
		if target == "" {
			return nil, fmt.Errorf("delete requires a target name")
		}
		args = append(args, "delete", resourceName, target)
	case syntax.ActionForceDel:
		if target == "" {
			return nil, fmt.Errorf("rm requires a target name")
		}
		args = append(args, "delete", resourceName, target, "--grace-period=0", "--force")
	default:
		return nil, fmt.Errorf("unsupported action %q", action)
	}

	args = append(args, rawArgs...)
	return args, nil
}
