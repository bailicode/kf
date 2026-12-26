package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bailicode/kf/internal/syntax"
)

func writeTempKubeconfig(t *testing.T, dir, ctxName, ns, server string) string {
	t.Helper()
	kc := `apiVersion: v1
kind: Config
current-context: ` + ctxName + `
clusters:
- name: c1
  cluster:
    server: ` + server + `
contexts:
- name: ` + ctxName + `
  context:
    cluster: c1
    user: u1
    namespace: ` + ns + `
users:
- name: u1
  user: {}
`
	p := filepath.Join(dir, "kubeconfig")
	if err := os.WriteFile(p, []byte(kc), 0o600); err != nil {
		t.Fatalf("write kubeconfig: %v", err)
	}
	return p
}

func TestResolveNamespacePrecedenceAndWarning(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	kc := writeTempKubeconfig(t, dir, "dev-cluster", "team-a", "https://127.0.0.1:6443")

	// 1. Default follows kubeconfig namespace with no warning.
	rt, err := Resolve(ResolveOptions{
		Flags:  syntax.Flags{Kubeconfig: kc},
		Getenv: func(k string) string { return "" },
	})
	if err != nil {
		t.Fatalf("Resolve error: %v", err)
	}
	if rt.Namespace != "team-a" || rt.Context != "dev-cluster" || len(rt.Warnings) != 0 {
		t.Fatalf("unexpected runtime: %+v", rt)
	}

	// 2. KF_NS overrides kubeconfig and emits warning.
	rt, err = Resolve(ResolveOptions{
		Flags: syntax.Flags{Kubeconfig: kc},
		Getenv: func(k string) string {
			if k == "KF_NS" {
				return "team-b"
			}
			return ""
		},
	})
	if err != nil {
		t.Fatalf("Resolve with KF_NS error: %v", err)
	}
	if rt.Namespace != "team-b" || len(rt.Warnings) != 1 || !strings.Contains(rt.Warnings[0], "KF_NS=team-b") {
		t.Fatalf("expected KF_NS override warning, got: %+v", rt)
	}

	// 3. Explicit -n wins over KF_NS without mismatch warning.
	rt, err = Resolve(ResolveOptions{
		Flags: syntax.Flags{Kubeconfig: kc, Namespace: "explicit"},
		Getenv: func(k string) string {
			if k == "KF_NS" {
				return "team-b"
			}
			return ""
		},
	})
	if err != nil {
		t.Fatalf("Resolve with -n error: %v", err)
	}
	if rt.Namespace != "explicit" || len(rt.Warnings) != 0 {
		t.Fatalf("expected explicit namespace without warning, got: %+v", rt)
	}
}

func TestLoadOptionalConfigYAML(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfgDir := filepath.Join(dir, "kf")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgContent := `protectedContexts:
  - "*prod*"
  - "live-*"
debugImage: registry.local/debug:1.0
debugNamespace: ops-debug
quiet: true
discoveryTTL: 5m
`
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), []byte(cfgContent), 0o600); err != nil {
		t.Fatal(err)
	}

	rt, err := Resolve(ResolveOptions{
		Flags: syntax.Flags{PrintOnly: true},
		Getenv: func(k string) string {
			if k == "XDG_CONFIG_HOME" {
				return dir
			}
			return ""
		},
	})
	if err != nil {
		t.Fatalf("Resolve with config.yaml failed: %v", err)
	}
	if rt.DebugImage != "registry.local/debug:1.0" || rt.DebugNamespace != "ops-debug" || !rt.Quiet {
		t.Fatalf("config.yaml not applied: %+v", rt)
	}
	if !IsProtectedContext("cn-PROD-01", rt.ProtectedContexts) {
		t.Fatalf("expected cn-PROD-01 to match *prod*")
	}
	if IsProtectedContext("dev-01", rt.ProtectedContexts) {
		t.Fatalf("expected dev-01 not to match protectedContexts")
	}
}
