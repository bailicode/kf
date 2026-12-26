package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bailicode/kf/internal/config"
	"github.com/bailicode/kf/internal/discovery"
	"github.com/bailicode/kf/internal/exitcode"
	"github.com/bailicode/kf/internal/runner"
)

type stubExecutor struct {
	calls     [][]string
	runFn     func(args []string, streams runner.IO) (int, error)
	captureFn func(args []string) ([]byte, []byte, int, error)
}

func (s *stubExecutor) Run(_ context.Context, _ string, args []string, streams runner.IO) (int, error) {
	s.calls = append(s.calls, append([]string(nil), args...))
	if s.runFn != nil {
		return s.runFn(args, streams)
	}
	return 0, nil
}

func (s *stubExecutor) RunCapture(_ context.Context, _ string, args []string) ([]byte, []byte, int, error) {
	s.calls = append(s.calls, append([]string(nil), args...))
	if s.captureFn != nil {
		return s.captureFn(args)
	}
	return nil, nil, 0, nil
}

func TestDetectInvocationName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		argv0      string
		wantName   string
		wantPlugin bool
	}{
		{argv0: "kf", wantName: "kf", wantPlugin: false},
		{argv0: "/usr/local/bin/kf", wantName: "kf", wantPlugin: false},
		{argv0: `C:\bin\kf.exe`, wantName: "kf", wantPlugin: false},
		{argv0: "kubectl-kf", wantName: "kubectl kf", wantPlugin: true},
		{argv0: "/usr/local/bin/kubectl-kf", wantName: "kubectl kf", wantPlugin: true},
		{argv0: `C:\tools\kubectl-kf.exe`, wantName: "kubectl kf", wantPlugin: true},
		{argv0: "kubectl-my_plugin-sub", wantName: "kubectl my-plugin sub", wantPlugin: true},
		{argv0: "", wantName: "kf", wantPlugin: false},
		{argv0: "   ", wantName: "kf", wantPlugin: false},
	}

	for _, tc := range tests {
		t.Run(tc.argv0, func(t *testing.T) {
			t.Parallel()
			gotName, gotPlugin := DetectInvocationName(tc.argv0)
			if gotName != tc.wantName || gotPlugin != tc.wantPlugin {
				t.Fatalf("DetectInvocationName(%q) = (%q, %v), want (%q, %v)",
					tc.argv0, gotName, gotPlugin, tc.wantName, tc.wantPlugin)
			}
		})
	}
}

func TestVersionPureStdout(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{{"--version"}, {"-v"}, {"version"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			code := Run(context.Background(), args, Options{Argv0: "kf", Stdout: &stdout, Stderr: &stderr})
			if code != exitcode.OK || stderr.Len() != 0 || !strings.Contains(stdout.String(), Version) || strings.Contains(stdout.String(), "\x1b[") {
				t.Fatalf("Run(%v) failed: code=%d stdout=%q stderr=%q", args, code, stdout.String(), stderr.String())
			}
		})
	}
}

func TestHelpPureStdoutAndPluginName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		argv0    string
		args     []string
		wantName string
	}{
		{name: "kf help flag", argv0: "kf", args: []string{"--help"}, wantName: "kf"},
		{name: "kf no args", argv0: "kf", args: nil, wantName: "kf"},
		{name: "plugin help flag", argv0: "kubectl-kf", args: []string{"--help"}, wantName: "kubectl kf"},
		{name: "plugin no args", argv0: `C:\bin\kubectl-kf.exe`, args: nil, wantName: "kubectl kf"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			code := Run(context.Background(), tc.args, Options{Argv0: tc.argv0, Stdout: &stdout, Stderr: &stderr})
			if code != exitcode.OK || stderr.Len() != 0 {
				t.Fatalf("Run code=%d stderr=%q", code, stderr.String())
			}
			out := stdout.String()
			if !strings.Contains(out, "help for "+tc.wantName) || !strings.Contains(out, tc.wantName+" [command]") {
				t.Fatalf("help stdout missing full command name %q:\n%s", tc.wantName, out)
			}
			if strings.Contains(out, "\x1b[") {
				t.Fatalf("help stdout contains ANSI:\n%q", out)
			}
		})
	}
}

func TestUnknownFlagReturnsUsageExitCode(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{"--unknown-flag"}, Options{Argv0: "kf", Stdout: &stdout, Stderr: &stderr})
	if code != exitcode.Usage || stdout.Len() != 0 || !strings.Contains(stderr.String(), "unknown flag") {
		t.Fatalf("Run(--unknown-flag) got code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestPrintOnlyAndScoping(t *testing.T) {
	t.Parallel()

	stub := &stubExecutor{}
	var stdout, stderr bytes.Buffer

	noFetcher := func(config.Runtime) (*discovery.Fetcher, bool) { return nil, false }

	// Cluster-scoped node omits -n.
	code := Run(context.Background(), []string{"--print-only", "no"}, Options{
		Argv0:      "kf",
		Stdout:     &stdout,
		Stderr:     &stderr,
		Executor:   stub,
		Getenv:     func(string) string { return "" },
		NewFetcher: noFetcher,
	})
	if code != 0 || len(stub.calls) != 0 || strings.Contains(stdout.String(), " -n ") {
		t.Fatalf("print-only no failed: code=%d calls=%v stdout=%q", code, stub.calls, stdout.String())
	}

	// Logs shorthand maps accurately.
	stdout.Reset()
	code = Run(context.Background(), []string{"--print-only", "-n", "pay", "po", "api", "logs", "p", "50"}, Options{
		Argv0:      "kf",
		Stdout:     &stdout,
		Stderr:     &stderr,
		Executor:   stub,
		Getenv:     func(string) string { return "" },
		NewFetcher: noFetcher,
	})
	if code != 0 || !strings.Contains(stdout.String(), "-n pay logs -p --tail=50 api") {
		t.Fatalf("print-only logs mismatch: code=%d stdout=%q", code, stdout.String())
	}

	// All-namespaces places -A strictly after get pods.
	stdout.Reset()
	code = Run(context.Background(), []string{"--print-only", "-A", "po"}, Options{
		Argv0:      "kf",
		Stdout:     &stdout,
		Stderr:     &stderr,
		Executor:   stub,
		Getenv:     func(string) string { return "" },
		NewFetcher: noFetcher,
	})
	if code != 0 || !strings.Contains(stdout.String(), "get pods -A") {
		t.Fatalf("print-only -A po mismatch: code=%d stdout=%q", code, stdout.String())
	}
}

func TestExitCodeFidelityAndExecFallback(t *testing.T) {
	t.Parallel()

	noFetcher := func(config.Runtime) (*discovery.Fetcher, bool) { return nil, false }
	var stdout, stderr bytes.Buffer
	isTTY := true

	// Non-zero exit code (137) is preserved verbatim.
	stub := &stubExecutor{
		runFn: func(args []string, streams runner.IO) (int, error) {
			return 137, nil
		},
	}
	code := Run(context.Background(), []string{"po", "api", "logs"}, Options{
		Argv0:      "kf",
		Stdout:     &stdout,
		Stderr:     &stderr,
		IsTTY:      &isTTY,
		Executor:   stub,
		Getenv:     func(string) string { return "" },
		NewFetcher: noFetcher,
	})
	if code != 137 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "\x1b[2m→ kubectl") {
		t.Fatalf("expected exit 137 + dimmed stderr echo, got code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}

	// exec falls back from /bin/bash (exit 127) to /bin/sh.
	var execCmds []string
	stubExec := &stubExecutor{
		runFn: func(args []string, streams runner.IO) (int, error) {
			execCmds = append(execCmds, strings.Join(args, " "))
			if len(execCmds) == 1 {
				return 127, nil
			}
			return 0, nil
		},
	}
	stderr.Reset()
	code = Run(context.Background(), []string{"exec", "api"}, Options{
		Argv0:      "kf",
		Stdout:     &stdout,
		Stderr:     &stderr,
		Executor:   stubExec,
		Getenv:     func(string) string { return "" },
		NewFetcher: noFetcher,
	})
	if code != 0 || len(execCmds) != 2 || !strings.HasSuffix(execCmds[0], "-- /bin/bash") || !strings.HasSuffix(execCmds[1], "-- /bin/sh") {
		t.Fatalf("exec bash->sh fallback failed: code=%d cmds=%v", code, execCmds)
	}
}

func TestCompleteWithLeadingNamespaceFlag(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/namespaces/pay/pods":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []any{
					map[string]any{"metadata": map[string]any{"name": "pay-gateway-0"}},
					map[string]any{"metadata": map[string]any{"name": "pay-worker-1"}},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{"__complete", "-n", "pay", "po", ""}, Options{
		Argv0:  "kf",
		Stdout: &stdout,
		Stderr: &stderr,
		Getenv: func(k string) string {
			if k == "XDG_CACHE_HOME" {
				return cacheDir
			}
			return ""
		},
		NewFetcher: func(config.Runtime) (*discovery.Fetcher, bool) {
			return &discovery.Fetcher{BaseURL: srv.URL, Client: srv.Client()}, true
		},
	})
	if code != exitcode.OK {
		t.Fatalf("__complete failed: code=%d stderr=%q", code, stderr.String())
	}
	out := stdout.String()
	if !strings.Contains(out, "pay-gateway-0") || !strings.Contains(out, "pay-worker-1") {
		t.Fatalf("expected pay namespace pods in completion output, got:\n%s", out)
	}
}

func TestAmbiguousDeleteZeroKubectlCallsAndRBAC403Fallback(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/namespaces/default/pods":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []any{
					map[string]any{"metadata": map[string]any{"name": "api-v1-aaa"}},
					map[string]any{"metadata": map[string]any{"name": "api-v1-bbb"}},
				},
			})
		case "/api/v1/namespaces/restricted/pods":
			w.WriteHeader(http.StatusForbidden)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	stub := &stubExecutor{}
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{"po", "api", "del"}, Options{
		Argv0:    "kf",
		Stdout:   &stdout,
		Stderr:   &stderr,
		Executor: stub,
		Getenv:   func(string) string { return "" },
		NewFetcher: func(config.Runtime) (*discovery.Fetcher, bool) {
			return &discovery.Fetcher{BaseURL: srv.URL, Client: srv.Client()}, true
		},
	})
	if code != exitcode.Ambiguous || len(stub.calls) != 0 {
		t.Fatalf("ambiguous delete MUST exit 3 with 0 kubectl calls, got code=%d calls=%v stderr=%s", code, stub.calls, stderr.String())
	}

	// RBAC 403 falls back to direct kubectl passthrough for single-object get/logs.
	stderr.Reset()
	code = Run(context.Background(), []string{"-n", "restricted", "po", "exact-pod", "logs"}, Options{
		Argv0:    "kf",
		Stdout:   &stdout,
		Stderr:   &stderr,
		Executor: stub,
		Getenv:   func(string) string { return "" },
		NewFetcher: func(config.Runtime) (*discovery.Fetcher, bool) {
			return &discovery.Fetcher{BaseURL: srv.URL, Client: srv.Client()}, true
		},
	})
	if code != 0 || len(stub.calls) != 1 || !strings.Contains(stderr.String(), "list forbidden") {
		t.Fatalf("RBAC 403 passthrough failed: code=%d calls=%v stderr=%s", code, stub.calls, stderr.String())
	}
}
