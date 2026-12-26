package workflow

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/bailicode/kf/internal/config"
	"github.com/bailicode/kf/internal/exitcode"
	"github.com/bailicode/kf/internal/runner"
	"github.com/bailicode/kf/internal/syntax"
)

// NodeDebugOptions configures the node-debug (x) workflow.
type NodeDebugOptions struct {
	Node      string
	Runtime   config.Runtime
	Flags     syntax.Flags
	Streams   runner.IO
	Echo      runner.EchoOptions
	Executor  runner.Executor
	PrintOnly bool
}

// RunNodeDebug prefers `kubectl debug node/<node> --profile=sysadmin` and handles PSA restricted
// guidance or legacy nsenter fallback with random pod naming and cleanup.
func RunNodeDebug(ctx context.Context, opts NodeDebugOptions) (int, error) {
	sc := runner.ScopeArgs(runner.ContextFlags{
		Kubeconfig: opts.Runtime.KubeconfigPath,
		Context:    opts.Runtime.Context,
		Namespace:  opts.Runtime.DebugNamespace,
		Namespaced: opts.Runtime.DebugNamespace != "",
	})

	useLegacy := opts.Flags.LegacyNsenter
	if !useLegacy && !opts.PrintOnly {
		helpOut, _, code, _ := opts.Executor.RunCapture(ctx, opts.Runtime.KubectlBin, []string{"debug", "--help"})
		if code != 0 || !strings.Contains(string(helpOut), "--profile") {
			useLegacy = true
			_, _ = fmt.Fprintf(opts.Streams.Stderr, "ℹ kubectl debug --profile not available; falling back to legacy nsenter pod.\n")
		}
	}

	if !useLegacy {
		args := append(append([]string(nil), sc...), "debug", "node/"+opts.Node, "-it", "--image="+opts.Runtime.DebugImage, "--profile=sysadmin")
		if opts.PrintOnly {
			_, _ = fmt.Fprintln(opts.Streams.Stdout, runner.FormatCommand(opts.Runtime.KubectlBin, args))
			return exitcode.OK, nil
		}

		runner.EmitCommandEcho(opts.Streams.Stderr, opts.Runtime.KubectlBin, args, opts.Echo)
		var errTee bytes.Buffer
		streams := opts.Streams
		if streams.Stderr != nil {
			streams.Stderr = &teeWriter{primary: streams.Stderr, capture: &errTee}
		} else {
			streams.Stderr = &errTee
		}

		code, err := opts.Executor.Run(ctx, opts.Runtime.KubectlBin, args, streams)
		if err != nil {
			return exitcode.General, err
		}
		if code != 0 {
			errLower := strings.ToLower(errTee.String())
			if strings.Contains(errLower, "podsecurity") || strings.Contains(errLower, "restricted") || strings.Contains(errLower, "violates pod security") {
				_, _ = fmt.Fprintf(opts.Streams.Stderr,
					"⚠ Blocked by Pod Security Admission (restricted). Re-run with --debug-ns <privileged-ns> or set debugNamespace in config.yaml.\n")
			}
			if strings.Contains(errLower, "errimagepull") || strings.Contains(errLower, "i/o timeout") || strings.Contains(errLower, "pull access denied") {
				_, _ = fmt.Fprintf(opts.Streams.Stderr,
					"⚠ Image pull failed for %q. Set an internal mirror via KF_IMAGE=<mirror> or --image <mirror>.\n", opts.Runtime.DebugImage)
			}
		}
		return code, nil
	}

	// Legacy nsenter pod fallback with crypto/rand suffix and explicit cleanup.
	podName := generateDebugPodName()
	overrides, err := buildNsenterOverrides(opts.Node, opts.Runtime.DebugImage)
	if err != nil {
		return exitcode.General, err
	}
	args := append(append([]string(nil), sc...), "run", podName,
		"--image="+opts.Runtime.DebugImage, "--restart=Never", "--rm", "-it",
		"--overrides="+overrides)

	if opts.PrintOnly {
		_, _ = fmt.Fprintln(opts.Streams.Stdout, runner.FormatCommand(opts.Runtime.KubectlBin, args))
		return exitcode.OK, nil
	}

	runner.EmitCommandEcho(opts.Streams.Stderr, opts.Runtime.KubectlBin, args, opts.Echo)
	code, runErr := opts.Executor.Run(ctx, opts.Runtime.KubectlBin, args, opts.Streams)

	// Best-effort cleanup of orphan debug pod when interrupted or exited abnormally.
	if code != 0 || ctx.Err() != nil {
		cleanupCtx := context.Background()
		delArgs := append(append([]string(nil), sc...), "delete", "pod", podName, "--ignore-not-found=true")
		_, _, _, _ = opts.Executor.RunCapture(cleanupCtx, opts.Runtime.KubectlBin, delArgs)
	}
	if runErr != nil {
		return exitcode.General, runErr
	}
	return code, nil
}

func generateDebugPodName() string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "kf-nodeshell-fallback"
	}
	return "kf-nodeshell-" + hex.EncodeToString(b)
}

func buildNsenterOverrides(node, image string) (string, error) {
	payload := map[string]any{
		"spec": map[string]any{
			"enableServiceLinks": false,
			"nodeName":           node,
			"hostPID":            true,
			"hostNetwork":        true,
			"tolerations":        []map[string]any{{"operator": "Exists"}},
			"containers": []map[string]any{
				{
					"name":            "nsenter",
					"image":           image,
					"stdin":           true,
					"stdinOnce":       true,
					"tty":             true,
					"securityContext": map[string]any{"privileged": true},
					"command":         []string{"nsenter", "--target", "1", "--mount", "--uts", "--ipc", "--net", "--pid", "--", "sh"},
				},
			},
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

type teeWriter struct {
	primary interface{ Write([]byte) (int, error) }
	capture *bytes.Buffer
}

func (t *teeWriter) Write(p []byte) (int, error) {
	_, _ = t.capture.Write(p)
	return t.primary.Write(p)
}
