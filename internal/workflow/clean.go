package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/bailicode/kf/internal/config"
	"github.com/bailicode/kf/internal/exitcode"
	"github.com/bailicode/kf/internal/runner"
	"github.com/bailicode/kf/internal/syntax"
)

// CleanOptions configures the clean workflow.
type CleanOptions struct {
	Namespace          string
	IncludeTerminating bool
	Runtime            config.Runtime
	Flags              syntax.Flags
	Streams            runner.IO
	Echo               runner.EchoOptions
	Executor           runner.Executor
	PrintOnly          bool
}

type podListJSON struct {
	Items []podItemJSON `json:"items"`
}

type podItemJSON struct {
	Metadata struct {
		Name              string   `json:"name"`
		Namespace         string   `json:"namespace"`
		DeletionTimestamp string   `json:"deletionTimestamp"`
		Finalizers        []string `json:"finalizers"`
	} `json:"metadata"`
	Status struct {
		Phase  string `json:"phase"`
		Reason string `json:"reason"`
		// Container statuses catch OOMKilled pods that may still be in Pending/CrashLoopBackOff.
		ContainerStatuses []struct {
			LastState struct {
				Terminated struct {
					Reason string `json:"reason"`
				} `json:"terminated"`
			} `json:"lastState"`
			State struct {
				Terminated struct {
					Reason string `json:"reason"`
				} `json:"terminated"`
			} `json:"state"`
		} `json:"containerStatuses"`
	} `json:"status"`
}

type stalePod struct {
	Namespace   string
	Name        string
	Reason      string
	Terminating bool
	Finalizers  []string
}

var cleanReasons = map[string]bool{
	"Evicted":                  true,
	"UnexpectedAdmissionError": true,
	"OutOfcpu":                 true,
	"OutOfmemory":              true,
	"OOMKilled":                true,
}

func classifyPods(raw []byte) ([]stalePod, error) {
	var list podListJSON
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("parse pods json: %w", err)
	}

	var out []stalePod
	for _, p := range list.Items {
		if p.Metadata.DeletionTimestamp != "" {
			out = append(out, stalePod{
				Namespace:   p.Metadata.Namespace,
				Name:        p.Metadata.Name,
				Reason:      "Terminating",
				Terminating: true,
				Finalizers:  p.Metadata.Finalizers,
			})
			continue
		}
		if reason := detectPodFailureReason(p); reason != "" {
			out = append(out, stalePod{
				Namespace: p.Metadata.Namespace,
				Name:      p.Metadata.Name,
				Reason:    reason,
			})
		}
	}
	return out, nil
}

func detectPodFailureReason(p podItemJSON) string {
	if cleanReasons[p.Status.Reason] {
		return p.Status.Reason
	}
	if strings.EqualFold(p.Status.Phase, "Failed") {
		if p.Status.Reason != "" {
			return p.Status.Reason
		}
		return "Failed"
	}
	for _, cs := range p.Status.ContainerStatuses {
		if cleanReasons[cs.State.Terminated.Reason] {
			return cs.State.Terminated.Reason
		}
		if cleanReasons[cs.LastState.Terminated.Reason] {
			return cs.LastState.Terminated.Reason
		}
	}
	return ""
}

// RunClean summarizes abnormal pods across namespaces or deletes them in one target namespace.
// Terminating pods with finalizers are NEVER force-deleted unless --include-terminating is passed.
func RunClean(ctx context.Context, opts CleanOptions) (int, error) {
	allNS := opts.Namespace == ""
	sc := runner.ScopeArgs(runner.ContextFlags{
		Kubeconfig:    opts.Runtime.KubeconfigPath,
		Context:       opts.Runtime.Context,
		Namespace:     opts.Namespace,
		AllNamespaces: allNS,
		Namespaced:    true,
	})
	getArgs := append(append([]string(nil), sc...), "get", "pods")
	if allNS {
		getArgs = append(getArgs, "-A")
	}
	getArgs = append(getArgs, "-o", "json")

	if opts.PrintOnly {
		_, _ = fmt.Fprintln(opts.Streams.Stdout, runner.FormatCommand(opts.Runtime.KubectlBin, getArgs))
		return exitcode.OK, nil
	}

	runner.EmitCommandEcho(opts.Streams.Stderr, opts.Runtime.KubectlBin, getArgs, opts.Echo)
	raw, errBuf, code, err := opts.Executor.RunCapture(ctx, opts.Runtime.KubectlBin, getArgs)
	if err != nil {
		return exitcode.General, err
	}
	if code != 0 {
		if len(errBuf) > 0 {
			_, _ = opts.Streams.Stderr.Write(errBuf)
		}
		return code, nil
	}

	pods, err := classifyPods(raw)
	if err != nil {
		return exitcode.General, err
	}

	var removable, terminating []stalePod
	for _, p := range pods {
		if p.Terminating {
			terminating = append(terminating, p)
		} else {
			removable = append(removable, p)
		}
	}

	// Summary-only mode when no namespace is provided.
	if allNS {
		counts := make(map[string]int)
		for _, p := range pods {
			counts[fmt.Sprintf("%s\t%s", p.Namespace, p.Reason)]++
		}
		keys := make([]string, 0, len(counts))
		for k := range counts {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if len(keys) == 0 {
			_, _ = fmt.Fprintln(opts.Streams.Stdout, "No stale or terminating pods found.")
			return exitcode.OK, nil
		}
		_, _ = fmt.Fprintln(opts.Streams.Stdout, "NAMESPACE\tREASON\tCOUNT")
		for _, k := range keys {
			_, _ = fmt.Fprintf(opts.Streams.Stdout, "%s\t%d\n", k, counts[k])
		}
		if len(terminating) > 0 {
			_, _ = fmt.Fprintf(opts.Streams.Stderr,
				"ℹ %d Terminating pod(s) reported above. They are NOT force-deleted by default.\n", len(terminating))
		}
		return exitcode.OK, nil
	}

	// Warn separately about Terminating pods and their blocking finalizers.
	for _, p := range terminating {
		fin := "<none>"
		if len(p.Finalizers) > 0 {
			fin = strings.Join(p.Finalizers, ", ")
		}
		_, _ = fmt.Fprintf(opts.Streams.Stderr,
			"⚠ Terminating pod %s/%s (finalizers: %s) — skipped unless --include-terminating is set.\n",
			p.Namespace, p.Name, fin)
	}

	targets := removable
	if opts.IncludeTerminating {
		targets = append(targets, terminating...)
	}
	if len(targets) == 0 {
		_, _ = fmt.Fprintf(opts.Streams.Stdout, "No removable pods in namespace %s.\n", opts.Namespace)
		return exitcode.OK, nil
	}

	if err := Confirm(ConfirmRequest{
		Context:       opts.Runtime.Context,
		Namespace:     opts.Namespace,
		Namespaced:    true,
		Resource:      "stale-pods",
		Target:        fmt.Sprintf("%d-pods", len(targets)),
		Action:        syntax.ActionDelete,
		Protected:     IsProtected(opts.Runtime),
		ForceWarning:  "batch delete abnormal pods",
		Yes:           opts.Flags.Yes,
		ConfirmTarget: opts.Flags.ConfirmTarget,
		IsTTY:         opts.Streams.IsTTY,
		Stdin:         opts.Streams.Stdin,
		Stderr:        opts.Streams.Stderr,
	}); err != nil {
		return exitcode.CodeOf(err), err
	}

	exitCode := exitcode.OK
	for _, p := range targets {
		delArgs := append(append([]string(nil), sc...), "delete", "pod", p.Name)
		if p.Terminating && opts.IncludeTerminating {
			delArgs = append(delArgs, "--grace-period=0", "--force")
		}
		runner.EmitCommandEcho(opts.Streams.Stderr, opts.Runtime.KubectlBin, delArgs, opts.Echo)
		c, delErr := opts.Executor.Run(ctx, opts.Runtime.KubectlBin, delArgs, opts.Streams)
		if delErr != nil {
			return exitcode.General, delErr
		}
		if c != 0 {
			exitCode = c
		}
	}
	return exitCode, nil
}
