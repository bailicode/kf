package workflow

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/bailicode/kf/internal/config"
	"github.com/bailicode/kf/internal/exitcode"
	"github.com/bailicode/kf/internal/runner"
	"github.com/bailicode/kf/internal/syntax"
)

// ApplyOptions configures the apply workflow.
type ApplyOptions struct {
	Target        string
	BaseDir       string
	Runtime       config.Runtime
	Flags         syntax.Flags
	Streams       runner.IO
	Echo          runner.EchoOptions
	Executor      runner.Executor
	PrintOnly     bool
	SkipFileCheck bool
}

// ResolveApplyPath locates a manifest file directly or under baseDir (trying .yaml/.yml suffixes).
func ResolveApplyPath(target, baseDir string) (string, error) {
	if strings.TrimSpace(target) == "" {
		return "", exitcode.Wrap(exitcode.Usage, fmt.Errorf("apply target is empty"))
	}
	var candidates []string
	if filepath.IsAbs(target) || strings.ContainsAny(target, `/\`) {
		candidates = append(candidates, target)
	} else {
		if baseDir != "" {
			candidates = append(candidates, filepath.Join(baseDir, target))
		} else {
			candidates = append(candidates, target)
		}
	}

	expanded := make([]string, 0, len(candidates)*3)
	for _, c := range candidates {
		expanded = append(expanded, c)
		if filepath.Ext(c) == "" {
			expanded = append(expanded, c+".yaml", c+".yml")
		}
	}

	for _, c := range expanded {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, nil
		}
	}
	return "", exitcode.Wrap(exitcode.General, fmt.Errorf("manifest file not found for %q", target))
}

// RunApply executes get -> diff (update) -> dry-run client/server (graceful 403/405 fallback) -> confirm -> apply -> get.
func RunApply(ctx context.Context, opts ApplyOptions) (int, error) {
	filePath := opts.Target
	if !opts.SkipFileCheck {
		resolved, err := ResolveApplyPath(opts.Target, opts.BaseDir)
		if err != nil {
			return exitcode.CodeOf(err), err
		}
		filePath = resolved
	}

	sc := runner.ScopeArgs(runner.ContextFlags{
		Kubeconfig: opts.Runtime.KubeconfigPath,
		Context:    opts.Runtime.Context,
		Namespace:  opts.Runtime.Namespace,
		Namespaced: opts.Flags.Namespace != "",
	})

	if opts.PrintOnly {
		cmds := [][]string{
			append(append([]string(nil), sc...), "diff", "-f", filePath),
			append(append([]string(nil), sc...), "apply", "--dry-run=client", "-f", filePath),
			append(append([]string(nil), sc...), "apply", "--dry-run=server", "-f", filePath),
			append(append([]string(nil), sc...), "apply", "-f", filePath),
		}
		for _, c := range cmds {
			_, _ = fmt.Fprintln(opts.Streams.Stdout, runner.FormatCommand(opts.Runtime.KubectlBin, c))
		}
		return exitcode.OK, nil
	}

	// 1. Check whether manifest resources already exist.
	getArgs := append(append([]string(nil), sc...), "get", "-f", filePath)
	_, _, getCode, err := opts.Executor.RunCapture(ctx, opts.Runtime.KubectlBin, getArgs)
	if err != nil {
		return exitcode.General, err
	}

	if getCode == 0 {
		diffArgs := append(append([]string(nil), sc...), "diff", "-f", filePath)
		runner.EmitCommandEcho(opts.Streams.Stderr, opts.Runtime.KubectlBin, diffArgs, opts.Echo)
		diffCode, diffErr := opts.Executor.Run(ctx, opts.Runtime.KubectlBin, diffArgs, opts.Streams)
		if diffErr != nil {
			return exitcode.General, diffErr
		}
		switch {
		case diffCode == 0:
			_, _ = fmt.Fprintf(opts.Streams.Stderr, "No diff detected for %s.\n", filePath)
		case diffCode == 1:
			_, _ = fmt.Fprintf(opts.Streams.Stderr, "Diff detected for %s (exit 1).\n", filePath)
		default:
			return diffCode, fmt.Errorf("kubectl diff failed with exit code %d", diffCode)
		}
	} else {
		_, _ = fmt.Fprintf(opts.Streams.Stderr, "New manifest detected: %s\n", filePath)
	}

	// 2. Client dry-run.
	clientDryArgs := append(append([]string(nil), sc...), "apply", "--dry-run=client", "-f", filePath)
	runner.EmitCommandEcho(opts.Streams.Stderr, opts.Runtime.KubectlBin, clientDryArgs, opts.Echo)
	if code, dryErr := opts.Executor.Run(ctx, opts.Runtime.KubectlBin, clientDryArgs, opts.Streams); dryErr != nil {
		return exitcode.General, dryErr
	} else if code != 0 {
		return code, fmt.Errorf("client dry-run failed with exit code %d", code)
	}

	// 3. Server dry-run (degrade gracefully on 403/405).
	serverDryArgs := append(append([]string(nil), sc...), "apply", "--dry-run=server", "-f", filePath)
	runner.EmitCommandEcho(opts.Streams.Stderr, opts.Runtime.KubectlBin, serverDryArgs, opts.Echo)
	_, srvErrBuf, srvCode, srvErr := opts.Executor.RunCapture(ctx, opts.Runtime.KubectlBin, serverDryArgs)
	if srvErr != nil {
		return exitcode.General, srvErr
	}
	if srvCode != 0 {
		errText := strings.ToLower(string(srvErrBuf))
		if strings.Contains(errText, "forbidden") || strings.Contains(errText, "method not allowed") ||
			strings.Contains(errText, "403") || strings.Contains(errText, "405") {
			_, _ = fmt.Fprintf(opts.Streams.Stderr, "⚠ server dry-run skipped due to permission/API limitation; continuing with client dry-run.\n")
		} else {
			if len(srvErrBuf) > 0 {
				_, _ = opts.Streams.Stderr.Write(srvErrBuf)
			}
			return srvCode, fmt.Errorf("server dry-run failed with exit code %d", srvCode)
		}
	}

	// 4. Confirm before mutating.
	if err := Confirm(ConfirmRequest{
		Context:       opts.Runtime.Context,
		Namespace:     opts.Runtime.Namespace,
		Namespaced:    opts.Flags.Namespace != "",
		Resource:      "manifest",
		Target:        filepath.Base(filePath),
		Action:        syntax.Action("apply"),
		FuzzyMatched:  false,
		Protected:     IsProtected(opts.Runtime),
		Yes:           opts.Flags.Yes,
		ConfirmTarget: opts.Flags.ConfirmTarget,
		IsTTY:         opts.Streams.IsTTY,
		Stdin:         opts.Streams.Stdin,
		Stderr:        opts.Streams.Stderr,
	}); err != nil {
		return exitcode.CodeOf(err), err
	}

	// 5. Apply and report status.
	applyArgs := append(append([]string(nil), sc...), "apply", "-f", filePath)
	runner.EmitCommandEcho(opts.Streams.Stderr, opts.Runtime.KubectlBin, applyArgs, opts.Echo)
	if code, applyErr := opts.Executor.Run(ctx, opts.Runtime.KubectlBin, applyArgs, opts.Streams); applyErr != nil {
		return exitcode.General, applyErr
	} else if code != 0 {
		return code, nil
	}

	runner.EmitCommandEcho(opts.Streams.Stderr, opts.Runtime.KubectlBin, getArgs, opts.Echo)
	return opts.Executor.Run(ctx, opts.Runtime.KubectlBin, getArgs, opts.Streams)
}
