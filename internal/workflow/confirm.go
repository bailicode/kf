// Package workflow implements safety confirmations and composite operational flows (apply, node-debug, clean).
package workflow

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"github.com/bailicode/kf/internal/config"
	"github.com/bailicode/kf/internal/exitcode"
	"github.com/bailicode/kf/internal/matcher"
	"github.com/bailicode/kf/internal/syntax"
)

// ConfirmRequest describes a mutating or destructive action requiring user confirmation.
type ConfirmRequest struct {
	Context       string
	Namespace     string
	Namespaced    bool
	Resource      string
	Target        string
	Action        syntax.Action
	FuzzyMatched  bool
	Protected     bool
	ForceWarning  string
	Yes           bool
	ConfirmTarget string
	IsTTY         bool
	Stdin         io.Reader
	Stderr        io.Writer
}

// EnforceMatchResult converts a matcher outcome into a concrete name or returns a hard exit code.
// Ambiguous matches ALWAYS abort with exitcode.Ambiguous (3) — zero silent first-hit selection.
func EnforceMatchResult(query, resource string, res matcher.Result) (string, error) {
	switch res.Status {
	case matcher.StatusUnique:
		return res.Match, nil
	case matcher.StatusAmbiguous:
		return "", exitcode.Wrap(exitcode.Ambiguous,
			fmt.Errorf("ambiguous %s target %q matched %d items:\n  - %s\n(add more characters or use @<exact-name>)",
				resource, query, len(res.Candidates), strings.Join(res.Candidates, "\n  - ")))
	default:
		return "", exitcode.Wrap(exitcode.General,
			fmt.Errorf("%s %q not found", resource, query))
	}
}

// CheckActionSupport enforces resource constraints for restart and delete actions.
func CheckActionSupport(action syntax.Action, res syntax.ResourceInfo, allowNodeDelete bool) error {
	switch action {
	case syntax.ActionRestart:
		switch strings.ToLower(res.Name) {
		case "deployments", "daemonsets", "statefulsets":
			return nil
		default:
			return exitcode.Wrap(exitcode.Unsupported,
				fmt.Errorf("restart is only supported for deployments, daemonsets, and statefulsets (got %s)", res.QualifiedName()))
		}
	case syntax.ActionDelete, syntax.ActionForceDel:
		if strings.EqualFold(res.Name, "nodes") && !allowNodeDelete {
			return exitcode.Wrap(exitcode.Unsupported,
				fmt.Errorf("deleting nodes is blocked by default (pass --allow-node-delete to override)"))
		}
	}
	return nil
}

// Confirm enforces safety confirmation rules:
// - Protected contexts require typing the exact target name (or --confirm-target); -y cannot bypass.
// - Regular contexts require y/Y for delete/rm or fuzzy-matched destructive actions (bypassable by -y).
func Confirm(req ConfirmRequest) error {
	scope := req.Resource + "/" + req.Target
	if req.Namespaced && req.Namespace != "" {
		scope = fmt.Sprintf("%s (ns=%s)", scope, req.Namespace)
	}
	ctxLabel := req.Context
	if ctxLabel == "" {
		ctxLabel = "<default>"
	}

	if req.Protected {
		if req.ConfirmTarget == req.Target && req.Target != "" {
			return nil
		}
		if req.ConfirmTarget != "" && req.ConfirmTarget != req.Target {
			return exitcode.Wrap(exitcode.Canceled,
				fmt.Errorf("protected context %q confirmation mismatch: got %q, expected %q", ctxLabel, req.ConfirmTarget, req.Target))
		}
		if !req.IsTTY || req.Stdin == nil {
			return exitcode.Wrap(exitcode.Canceled,
				fmt.Errorf("protected context %q blocks non-interactive %s on %s (pass --confirm-target %q)", ctxLabel, req.Action, scope, req.Target))
		}
		_, _ = fmt.Fprintf(req.Stderr, "⚠ PROTECTED CONTEXT [%s]: %s %s\n", ctxLabel, req.Action, scope)
		if req.ForceWarning != "" {
			_, _ = fmt.Fprintf(req.Stderr, "⚠ %s\n", req.ForceWarning)
		}
		_, _ = fmt.Fprintf(req.Stderr, "Type the exact target name %q to confirm: ", req.Target)
		line, err := readLine(req.Stdin)
		if err != nil || strings.TrimSpace(line) != req.Target {
			return exitcode.Wrap(exitcode.Canceled, fmt.Errorf("aborted: target name did not match %q", req.Target))
		}
		return nil
	}

	// Regular context confirmation.
	needsConfirm := req.Action == syntax.ActionDelete || req.Action == syntax.ActionForceDel ||
		req.Action == syntax.Action("apply") ||
		(req.FuzzyMatched && req.Action.IsDestructive())
	if !needsConfirm || req.Yes {
		return nil
	}
	if !req.IsTTY || req.Stdin == nil {
		return exitcode.Wrap(exitcode.Canceled,
			fmt.Errorf("refusing non-interactive %s on %s without --yes", req.Action, scope))
	}

	_, _ = fmt.Fprintf(req.Stderr, "Confirm %s on %s (context=%s)", req.Action, scope, ctxLabel)
	if req.ForceWarning != "" {
		_, _ = fmt.Fprintf(req.Stderr, " [%s]", req.ForceWarning)
	}
	_, _ = fmt.Fprintf(req.Stderr, " [y/N]: ")
	line, err := readLine(req.Stdin)
	if err != nil {
		return exitcode.Wrap(exitcode.Canceled, fmt.Errorf("aborted"))
	}
	ans := strings.ToLower(strings.TrimSpace(line))
	if ans != "y" && ans != "yes" {
		return exitcode.Wrap(exitcode.Canceled, fmt.Errorf("aborted by user"))
	}
	return nil
}

// IsProtected reports whether the runtime's current context matches protectedContexts.
func IsProtected(rt config.Runtime) bool {
	return config.IsProtectedContext(rt.Context, rt.ProtectedContexts)
}

func readLine(r io.Reader) (string, error) {
	br := bufio.NewReader(r)
	line, err := br.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return line, nil
}
