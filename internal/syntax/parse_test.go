package syntax

import (
	"reflect"
	"testing"

	"github.com/bailicode/kf/internal/exitcode"
)

func TestParsePostfixGrammar(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		args      []string
		wantKind  Kind
		wantRes   string
		wantTgt   string
		wantExact bool
		wantAct   Action
		wantRaw   []string
		wantSub   string
		wantCont  string
		wantCode  int
	}{
		{name: "empty args -> help", args: nil, wantKind: KindHelp},
		{name: "list pods", args: []string{"po"}, wantKind: KindResource, wantRes: "po", wantAct: ActionList},
		{name: "list pods wide modifier", args: []string{"po", "wide"}, wantKind: KindResource, wantRes: "po", wantAct: ActionWide},
		{name: "list pods w modifier", args: []string{"po", "w"}, wantKind: KindResource, wantRes: "po", wantAct: ActionWide},
		{name: "list pods ww modifier", args: []string{"po", "ww"}, wantKind: KindResource, wantRes: "po", wantAct: ActionWatch},
		{name: "escape target named wide with @", args: []string{"po", "@wide"}, wantKind: KindResource, wantRes: "po", wantTgt: "wide", wantExact: true, wantAct: ActionList},
		{name: "escape target named wide with --exact", args: []string{"--exact", "po", "wide"}, wantKind: KindResource, wantRes: "po", wantTgt: "wide", wantExact: true, wantAct: ActionList},
		{name: "target named wide with desc action", args: []string{"po", "wide", "desc"}, wantKind: KindResource, wantRes: "po", wantTgt: "wide", wantAct: ActionDescribe},
		{name: "describe pod with namespace flag after", args: []string{"po", "api", "desc", "-n", "pay"}, wantKind: KindResource, wantRes: "po", wantTgt: "api", wantAct: ActionDescribe},
		{name: "yaml alias y", args: []string{"svc", "web", "y"}, wantKind: KindResource, wantRes: "svc", wantTgt: "web", wantAct: ActionYAML},
		{name: "json output", args: []string{"deploy", "api", "json"}, wantKind: KindResource, wantRes: "deploy", wantTgt: "api", wantAct: ActionJSON},
		{name: "passthrough after --", args: []string{"po", "--", "-l", "app=web", "--sort-by=.metadata.name"}, wantKind: KindResource, wantRes: "po", wantAct: ActionList, wantRaw: []string{"-l", "app=web", "--sort-by=.metadata.name"}},
		{name: "apply alias p", args: []string{"p", "app.yaml"}, wantKind: KindApply, wantTgt: "app.yaml"},
		{name: "exec shorthand", args: []string{"e", "api", "app"}, wantKind: KindExec, wantRes: "pods", wantTgt: "api", wantAct: ActionExec, wantCont: "app"},
		{name: "node debug x", args: []string{"x", "worker-1"}, wantKind: KindNodeDebug, wantRes: "nodes", wantTgt: "worker-1"},
		{name: "clean namespace", args: []string{"clean", "dev"}, wantKind: KindClean, wantTgt: "dev"},
		{name: "cache refresh", args: []string{"cache", "refresh"}, wantKind: KindCache, wantSub: "refresh"},
		{name: "cache default info", args: []string{"cache"}, wantKind: KindCache, wantSub: "info"},
		{name: "completion zsh", args: []string{"completion", "zsh"}, wantKind: KindCompletion, wantSub: "zsh"},
		{name: "unknown action -> usage error", args: []string{"po", "api", "bogus"}, wantCode: exitcode.Usage},
		{name: "unknown flag -> usage error", args: []string{"--nope", "po"}, wantCode: exitcode.Usage},
		{name: "missing apply target -> usage error", args: []string{"apply"}, wantCode: exitcode.Usage},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := Parse(tc.args)
			if tc.wantCode != 0 {
				if code := exitcode.CodeOf(err); code != tc.wantCode {
					t.Fatalf("Parse(%v) err=%v code=%d, want code=%d", tc.args, err, code, tc.wantCode)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse(%v) unexpected error: %v", tc.args, err)
			}
			if got.Kind != tc.wantKind || got.Resource != tc.wantRes || got.Target != tc.wantTgt ||
				got.TargetExact != tc.wantExact || got.Action != tc.wantAct || got.SubAction != tc.wantSub ||
				got.Container != tc.wantCont {
				t.Fatalf("Parse(%v) = %+v, mismatch", tc.args, got)
			}
			if !reflect.DeepEqual(got.RawKubectlArgs, tc.wantRaw) {
				t.Fatalf("Parse(%v) RawKubectlArgs = %v, want %v", tc.args, got.RawKubectlArgs, tc.wantRaw)
			}
		})
	}
}

func TestParseLogsArgs(t *testing.T) {
	t.Parallel()

	cmd, err := Parse([]string{"po", "api", "logs", "p", "50", "app", "--since=10m", "-f", "--timestamps"})
	if err != nil {
		t.Fatalf("Parse unexpected error: %v", err)
	}
	want := &LogsSpec{
		Previous:   true,
		Follow:     true,
		HasTail:    true,
		TailLines:  50,
		Container:  "app",
		Since:      "10m",
		Timestamps: true,
	}
	if !reflect.DeepEqual(cmd.Logs, want) {
		t.Fatalf("Logs = %+v, want %+v", cmd.Logs, want)
	}

	tailCmd, err := Parse([]string{"po", "api", "tailf"})
	if err != nil {
		t.Fatalf("Parse tailf error: %v", err)
	}
	if !tailCmd.Logs.Follow || !tailCmd.Logs.HasTail || tailCmd.Logs.TailLines != 15 {
		t.Fatalf("tailf default mismatch: %+v", tailCmd.Logs)
	}
}

func TestLookupBuiltinScoping(t *testing.T) {
	t.Parallel()

	no, ok := LookupBuiltin("no")
	if !ok || no.Namespaced {
		t.Fatalf("expected nodes to be cluster-scoped, got (%+v, %v)", no, ok)
	}
	po, ok := LookupBuiltin("po")
	if !ok || !po.Namespaced {
		t.Fatalf("expected pods to be namespaced, got (%+v, %v)", po, ok)
	}
	d, ok := LookupBuiltin("d")
	if !ok || d.Name != "deployments" || d.Group != "apps" {
		t.Fatalf("expected d alias to map to deployments.apps, got (%+v, %v)", d, ok)
	}
}
