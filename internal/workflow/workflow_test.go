package workflow

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bailicode/kf/internal/config"
	"github.com/bailicode/kf/internal/exitcode"
	"github.com/bailicode/kf/internal/matcher"
	"github.com/bailicode/kf/internal/runner"
	"github.com/bailicode/kf/internal/syntax"
)

type fakeCall struct {
	bin  string
	args []string
}

type fakeExecutor struct {
	calls       []fakeCall
	onRun       func(args []string, streams runner.IO) (int, error)
	onCapture   func(args []string) ([]byte, []byte, int, error)
	captureOnly bool
}

func (f *fakeExecutor) Run(_ context.Context, bin string, args []string, streams runner.IO) (int, error) {
	f.calls = append(f.calls, fakeCall{bin: bin, args: append([]string(nil), args...)})
	if f.onRun != nil {
		return f.onRun(args, streams)
	}
	return 0, nil
}

func (f *fakeExecutor) RunCapture(_ context.Context, bin string, args []string) ([]byte, []byte, int, error) {
	f.calls = append(f.calls, fakeCall{bin: bin, args: append([]string(nil), args...)})
	if f.onCapture != nil {
		return f.onCapture(args)
	}
	return nil, nil, 0, nil
}

func TestEnforceMatchResultAmbiguousReturnsExit3(t *testing.T) {
	t.Parallel()

	res := matcher.Match("api", []string{"api-v1-aaa", "api-v1-bbb"}, false)
	_, err := EnforceMatchResult("api", "pods", res)
	if code := exitcode.CodeOf(err); code != exitcode.Ambiguous {
		t.Fatalf("expected Ambiguous exit code %d, got %d (err=%v)", exitcode.Ambiguous, code, err)
	}
	if !strings.Contains(err.Error(), "api-v1-aaa") || !strings.Contains(err.Error(), "api-v1-bbb") {
		t.Fatalf("error should list candidates, got: %v", err)
	}
}

func TestCheckActionSupport(t *testing.T) {
	t.Parallel()

	cm := syntax.ResourceInfo{Name: "configmaps", Namespaced: true}
	if code := exitcode.CodeOf(CheckActionSupport(syntax.ActionRestart, cm, false)); code != exitcode.Unsupported {
		t.Fatalf("expected Unsupported (%d) for cm restart, got %d", exitcode.Unsupported, code)
	}
	dep := syntax.ResourceInfo{Group: "apps", Name: "deployments", Namespaced: true}
	if err := CheckActionSupport(syntax.ActionRestart, dep, false); err != nil {
		t.Fatalf("deployments restart should be allowed, got: %v", err)
	}
	no := syntax.ResourceInfo{Name: "nodes", Namespaced: false}
	if code := exitcode.CodeOf(CheckActionSupport(syntax.ActionDelete, no, false)); code != exitcode.Unsupported {
		t.Fatalf("expected node delete blocked by default, got %d", code)
	}
	if err := CheckActionSupport(syntax.ActionDelete, no, true); err != nil {
		t.Fatalf("expected node delete allowed with override, got: %v", err)
	}
}

func TestProtectedContextBlocksYesAndRequiresExactName(t *testing.T) {
	t.Parallel()

	var stderr bytes.Buffer
	// -y cannot bypass protected context.
	err := Confirm(ConfirmRequest{
		Context:    "cn-prod-01",
		Namespace:  "pay",
		Namespaced: true,
		Resource:   "pods",
		Target:     "order-api-1",
		Action:     syntax.ActionDelete,
		Protected:  true,
		Yes:        true,
		IsTTY:      true,
		Stdin:      strings.NewReader("y\n"),
		Stderr:     &stderr,
	})
	if code := exitcode.CodeOf(err); code != exitcode.Canceled {
		t.Fatalf("expected protected context to reject 'y' with exit %d, got %d (%v)", exitcode.Canceled, code, err)
	}

	// Exact target name passes.
	err = Confirm(ConfirmRequest{
		Context:    "cn-prod-01",
		Namespace:  "pay",
		Namespaced: true,
		Resource:   "pods",
		Target:     "order-api-1",
		Action:     syntax.ActionDelete,
		Protected:  true,
		IsTTY:      true,
		Stdin:      strings.NewReader("order-api-1\n"),
		Stderr:     &stderr,
	})
	if err != nil {
		t.Fatalf("expected exact target name to confirm, got: %v", err)
	}

	// --confirm-target also passes non-interactively.
	err = Confirm(ConfirmRequest{
		Context:       "cn-prod-01",
		Namespace:     "pay",
		Namespaced:    true,
		Resource:      "pods",
		Target:        "order-api-1",
		Action:        syntax.ActionDelete,
		Protected:     true,
		ConfirmTarget: "order-api-1",
		IsTTY:         false,
		Stderr:        &stderr,
	})
	if err != nil {
		t.Fatalf("expected --confirm-target match to pass, got: %v", err)
	}
}

func TestRunApplyUpdateWithServerDryRun403Fallback(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	manifest := filepath.Join(dir, "app.yaml")
	if err := os.WriteFile(manifest, []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: demo\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	exec := &fakeExecutor{
		onCapture: func(args []string) ([]byte, []byte, int, error) {
			joined := strings.Join(args, " ")
			if strings.Contains(joined, "get -f") {
				return []byte("demo"), nil, 0, nil
			}
			if strings.Contains(joined, "--dry-run=server") {
				return nil, []byte("Error from server (Forbidden): 403"), 1, nil
			}
			return nil, nil, 0, nil
		},
		onRun: func(args []string, _ runner.IO) (int, error) {
			if strings.Join(args, " ") != "" && args[0] == "diff" {
				return 1, nil // diff detected
			}
			return 0, nil
		},
	}

	var stdout, stderr bytes.Buffer
	code, err := RunApply(context.Background(), ApplyOptions{
		Target:   "app",
		BaseDir:  dir,
		Runtime:  config.Runtime{KubectlBin: "kubectl", Context: "dev", Namespace: "default"},
		Flags:    syntax.Flags{Yes: true},
		Streams:  runner.IO{Stdout: &stdout, Stderr: &stderr},
		Executor: exec,
	})
	if err != nil || code != 0 {
		t.Fatalf("RunApply failed: code=%d err=%v stderr=%s", code, err, stderr.String())
	}
	if !strings.Contains(stderr.String(), "server dry-run skipped") {
		t.Fatalf("expected graceful server dry-run warning, got stderr: %s", stderr.String())
	}

	// Non-interactive apply without --yes must abort with exitcode.Canceled (4) and skip real apply.
	execNoYes := &fakeExecutor{
		onCapture: func(args []string) ([]byte, []byte, int, error) {
			if strings.Contains(strings.Join(args, " "), "get -f") {
				return nil, nil, 1, nil // new manifest
			}
			return nil, nil, 0, nil // server dry-run succeeds
		},
	}
	stderr.Reset()
	code, err = RunApply(context.Background(), ApplyOptions{
		Target:   "app",
		BaseDir:  dir,
		Runtime:  config.Runtime{KubectlBin: "kubectl", Context: "dev", Namespace: "default"},
		Flags:    syntax.Flags{},
		Streams:  runner.IO{Stdout: &stdout, Stderr: &stderr, IsTTY: false},
		Executor: execNoYes,
	})
	if code != exitcode.Canceled || exitcode.CodeOf(err) != exitcode.Canceled {
		t.Fatalf("expected non-interactive apply without --yes to return Canceled (4), got code=%d err=%v", code, err)
	}
	for _, c := range execNoYes.calls {
		joined := strings.Join(c.args, " ")
		if strings.Contains(joined, "apply -f") && !strings.Contains(joined, "--dry-run") {
			t.Fatalf("real kubectl apply must NOT run when confirmation is canceled: %s", joined)
		}
	}
}

func TestRunNodeDebugPSAGuidanceAndLegacyFallback(t *testing.T) {
	t.Parallel()

	// 1. Modern kubectl debug rejected by PSA restricted.
	execModern := &fakeExecutor{
		onCapture: func(args []string) ([]byte, []byte, int, error) {
			return []byte("--profile=general"), nil, 0, nil
		},
		onRun: func(args []string, streams runner.IO) (int, error) {
			_, _ = fmt.Fprintln(streams.Stderr, "Error: violates PodSecurity \"restricted:latest\"")
			return 1, nil
		},
	}
	var stdout, stderr bytes.Buffer
	code, err := RunNodeDebug(context.Background(), NodeDebugOptions{
		Node:     "worker-1",
		Runtime:  config.Runtime{KubectlBin: "kubectl", DebugImage: "alpine:3.20"},
		Streams:  runner.IO{Stdout: &stdout, Stderr: &stderr},
		Executor: execModern,
	})
	if err != nil || code != 1 {
		t.Fatalf("expected exit 1 on PSA denial, got code=%d err=%v", code, err)
	}
	if !strings.Contains(stderr.String(), "--debug-ns") {
		t.Fatalf("expected --debug-ns guidance in stderr, got: %s", stderr.String())
	}

	// 2. Legacy nsenter fallback cleans up orphan pod on failure.
	execLegacy := &fakeExecutor{
		onRun: func(args []string, _ runner.IO) (int, error) {
			return 1, nil
		},
	}
	stderr.Reset()
	code, err = RunNodeDebug(context.Background(), NodeDebugOptions{
		Node:     "worker-1",
		Runtime:  config.Runtime{KubectlBin: "kubectl", DebugImage: "alpine:3.20"},
		Flags:    syntax.Flags{LegacyNsenter: true},
		Streams:  runner.IO{Stdout: &stdout, Stderr: &stderr},
		Executor: execLegacy,
	})
	if err != nil || code != 1 {
		t.Fatalf("legacy fallback unexpected result: code=%d err=%v", code, err)
	}
	var sawDelete bool
	for _, c := range execLegacy.calls {
		if len(c.args) >= 2 && c.args[0] == "delete" && c.args[1] == "pod" {
			sawDelete = true
		}
	}
	if !sawDelete {
		t.Fatalf("expected orphan debug pod cleanup call, got calls: %+v", execLegacy.calls)
	}
}

func TestRunCleanSkipsTerminatingByDefault(t *testing.T) {
	t.Parallel()

	podsJSON := `{
  "items": [
    {"metadata":{"name":"evicted-1","namespace":"dev"},"status":{"phase":"Failed","reason":"Evicted"}},
    {"metadata":{"name":"stuck-1","namespace":"dev","deletionTimestamp":"2026-12-26T00:00:00Z","finalizers":["example.io/finalizer"]},"status":{"phase":"Running"}}
  ]
}`
	exec := &fakeExecutor{
		onCapture: func(args []string) ([]byte, []byte, int, error) {
			return []byte(podsJSON), nil, 0, nil
		},
	}
	var stdout, stderr bytes.Buffer
	code, err := RunClean(context.Background(), CleanOptions{
		Namespace: "dev",
		Runtime:   config.Runtime{KubectlBin: "kubectl", Context: "dev"},
		Flags:     syntax.Flags{Yes: true},
		Streams:   runner.IO{Stdout: &stdout, Stderr: &stderr},
		Executor:  exec,
	})
	if err != nil || code != 0 {
		t.Fatalf("RunClean failed: code=%d err=%v", code, err)
	}
	var deleted []string
	for _, c := range exec.calls {
		if strings.Contains(strings.Join(c.args, " "), "delete pod") {
			deleted = append(deleted, strings.Join(c.args, " "))
		}
	}
	if len(deleted) != 1 || !strings.Contains(deleted[0], "evicted-1") {
		t.Fatalf("expected only evicted-1 deleted (skipping stuck-1 Terminating), got: %v", deleted)
	}
	if !strings.Contains(stderr.String(), "example.io/finalizer") {
		t.Fatalf("expected finalizer warning in stderr, got: %s", stderr.String())
	}
}

func TestRunCleanSummaryPlacesAllNamespacesAfterGet(t *testing.T) {
	t.Parallel()

	exec := &fakeExecutor{
		onCapture: func(args []string) ([]byte, []byte, int, error) {
			return []byte(`{"items":[]}`), nil, 0, nil
		},
	}
	var stdout, stderr bytes.Buffer
	code, err := RunClean(context.Background(), CleanOptions{
		Runtime:  config.Runtime{KubectlBin: "kubectl", Context: "kind-test"},
		Streams:  runner.IO{Stdout: &stdout, Stderr: &stderr},
		Executor: exec,
	})
	if err != nil || code != 0 {
		t.Fatalf("RunClean summary failed: code=%d err=%v", code, err)
	}
	if len(exec.calls) != 1 {
		t.Fatalf("expected 1 kubectl call, got %d: %+v", len(exec.calls), exec.calls)
	}
	args := exec.calls[0].args
	getIdx, allIdx := -1, -1
	for i, a := range args {
		if a == "get" && getIdx == -1 {
			getIdx = i
		}
		if a == "-A" {
			allIdx = i
		}
	}
	if getIdx == -1 || allIdx <= getIdx {
		t.Fatalf("expected -A after get in clean summary call, got: %v", args)
	}
}
