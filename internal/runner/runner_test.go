package runner

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/bailicode/kf/internal/syntax"
)

func TestScopeArgsMutualExclusion(t *testing.T) {
	t.Parallel()

	// Cluster-scoped resource omits -n and -A.
	got := ScopeArgs(ContextFlags{Context: "dev", Namespace: "pay", AllNamespaces: true, Namespaced: false})
	want := []string{"--context", "dev"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("cluster-scoped ScopeArgs = %v, want %v", got, want)
	}

	// All-namespaces takes precedence over -n.
	got = ScopeArgs(ContextFlags{Context: "dev", Namespace: "pay", AllNamespaces: true, Namespaced: true})
	want = []string{"--context", "dev", "-A"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("all-namespaces ScopeArgs = %v, want %v", got, want)
	}
}

func TestBuildResourceArgs(t *testing.T) {
	t.Parallel()

	sc := ContextFlags{Context: "prod", Namespace: "pay", Namespaced: true}

	// logs with shorthand flags.
	logsArgs, err := BuildResourceArgs(sc, "pods", "api-123", syntax.ActionLogs, &syntax.LogsSpec{
		Previous:  true,
		HasTail:   true,
		TailLines: 50,
		Container: "app",
	}, "", nil)
	if err != nil {
		t.Fatalf("BuildResourceArgs logs error: %v", err)
	}
	wantLogs := []string{"--context", "prod", "-n", "pay", "logs", "-p", "--tail=50", "-c", "app", "api-123"}
	if !reflect.DeepEqual(logsArgs, wantLogs) {
		t.Fatalf("logs args = %v, want %v", logsArgs, wantLogs)
	}

	// exec includes "--" and default /bin/bash.
	execArgs, err := BuildResourceArgs(sc, "pods", "api-123", syntax.ActionExec, nil, "sidecar", nil)
	if err != nil {
		t.Fatalf("BuildResourceArgs exec error: %v", err)
	}
	wantExec := []string{"--context", "prod", "-n", "pay", "exec", "-it", "-c", "sidecar", "api-123", "--", "/bin/bash"}
	if !reflect.DeepEqual(execArgs, wantExec) {
		t.Fatalf("exec args = %v, want %v", execArgs, wantExec)
	}

	// exec with custom command preserves args verbatim after "--".
	execCustom, err := BuildResourceArgs(sc, "pods", "api-123", syntax.ActionExec, nil, "", []string{"env", "FOO=bar"})
	if err != nil {
		t.Fatalf("BuildResourceArgs exec custom error: %v", err)
	}
	wantCustom := []string{"--context", "prod", "-n", "pay", "exec", "-it", "api-123", "--", "env", "FOO=bar"}
	if !reflect.DeepEqual(execCustom, wantCustom) {
		t.Fatalf("exec custom args = %v, want %v", execCustom, wantCustom)
	}
}

func TestEmitCommandEchoStderrOnly(t *testing.T) {
	t.Parallel()

	var stderr bytes.Buffer
	EmitCommandEcho(&stderr, "kubectl", []string{"-n", "pay", "get", "pods"}, EchoOptions{IsTTY: true})
	if !strings.Contains(stderr.String(), "\x1b[2m→ kubectl -n pay get pods\x1b[0m\n") {
		t.Fatalf("expected dimmed echo on TTY, got %q", stderr.String())
	}

	stderr.Reset()
	EmitCommandEcho(&stderr, "kubectl", []string{"-n", "pay", "get", "pods"}, EchoOptions{IsTTY: false, ShowCmd: true})
	if strings.Contains(stderr.String(), "\x1b[") || !strings.Contains(stderr.String(), "→ kubectl -n pay get pods") {
		t.Fatalf("expected plain echo when non-TTY + --show-cmd, got %q", stderr.String())
	}

	stderr.Reset()
	EmitCommandEcho(&stderr, "kubectl", []string{"get", "pods"}, EchoOptions{IsTTY: true, Quiet: true})
	if stderr.Len() != 0 {
		t.Fatalf("expected empty echo when Quiet=true, got %q", stderr.String())
	}
}

func TestFilterTableLiteralNoRegexInjection(t *testing.T) {
	t.Parallel()

	raw := "NAME        READY   STATUS\napi[0].foo  1/1     Running\napix0yfoo   1/1     Running\n"
	got := FilterTableLiteral(raw, "api[0].foo")
	if !strings.Contains(got, "api[0].foo") || strings.Contains(got, "apix0yfoo") || !strings.HasPrefix(got, "NAME") {
		t.Fatalf("literal filter failed:\n%s", got)
	}
}
