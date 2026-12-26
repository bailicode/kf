package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/bailicode/kf/internal/completion"
	"github.com/bailicode/kf/internal/config"
	"github.com/bailicode/kf/internal/discovery"
	"github.com/bailicode/kf/internal/exitcode"
	"github.com/bailicode/kf/internal/matcher"
	"github.com/bailicode/kf/internal/runner"
	"github.com/bailicode/kf/internal/syntax"
	"github.com/bailicode/kf/internal/workflow"
	"github.com/spf13/cobra"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

func (e *engine) dispatch(ctx context.Context, args []string) int {
	cmd, err := syntax.Parse(args)
	if err != nil {
		_, _ = fmt.Fprintf(e.opts.Stderr, "Error: %v\n", err)
		return exitcode.CodeOf(err)
	}

	switch cmd.Kind {
	case syntax.KindHelp:
		return e.printHelp()
	case syntax.KindVersion:
		_, _ = fmt.Fprintln(e.opts.Stdout, VersionString(e.displayName))
		return exitcode.OK
	case syntax.KindCompletion:
		return e.printCompletion(cmd.SubAction)
	}

	rt, err := config.Resolve(config.ResolveOptions{Flags: cmd.Flags, Getenv: e.opts.Getenv})
	if err != nil {
		_, _ = fmt.Fprintf(e.opts.Stderr, "Error: %v\n", err)
		return exitcode.CodeOf(err)
	}
	for _, w := range rt.Warnings {
		_, _ = fmt.Fprintln(e.opts.Stderr, w)
	}

	echo := runner.EchoOptions{
		Quiet:   rt.Quiet,
		ShowCmd: cmd.Flags.ShowCmd,
		Plain:   cmd.Flags.Plain,
		IsTTY:   e.isTTY,
		NoColor: e.getenv("NO_COLOR") != "",
	}
	streams := runner.IO{
		Stdin:  e.opts.Stdin,
		Stdout: e.opts.Stdout,
		Stderr: e.opts.Stderr,
		IsTTY:  e.isTTY,
	}
	store := discovery.NewStore(rt.CacheDir)

	switch cmd.Kind {
	case syntax.KindCache:
		return e.runCache(ctx, cmd.SubAction, rt, store)
	case syntax.KindApply:
		baseDir := strings.TrimSpace(e.getenv("KF_PATH"))
		if baseDir == "" {
			if wd, wdErr := os.Getwd(); wdErr == nil {
				baseDir = wd
			}
		}
		code, wfErr := workflow.RunApply(ctx, workflow.ApplyOptions{
			Target:    cmd.Target,
			BaseDir:   baseDir,
			Runtime:   rt,
			Flags:     cmd.Flags,
			Streams:   streams,
			Echo:      echo,
			Executor:  e.opts.Executor,
			PrintOnly: cmd.Flags.PrintOnly,
		})
		if wfErr != nil {
			_, _ = fmt.Fprintf(e.opts.Stderr, "Error: %v\n", wfErr)
		}
		return code
	case syntax.KindClean:
		code, wfErr := workflow.RunClean(ctx, workflow.CleanOptions{
			Namespace:          cmd.Target,
			IncludeTerminating: cmd.Flags.IncludeTerminating,
			Runtime:            rt,
			Flags:              cmd.Flags,
			Streams:            streams,
			Echo:               echo,
			Executor:           e.opts.Executor,
			PrintOnly:          cmd.Flags.PrintOnly,
		})
		if wfErr != nil {
			_, _ = fmt.Fprintf(e.opts.Stderr, "Error: %v\n", wfErr)
		}
		return code
	case syntax.KindNodeDebug:
		resInfo, _ := syntax.LookupBuiltin("nodes")
		nodeName, matchErr := e.resolveTarget(ctx, rt, store, resInfo, cmd.Target, cmd.TargetExact, cmd.Flags.PrintOnly)
		if matchErr != nil {
			_, _ = fmt.Fprintf(e.opts.Stderr, "Error: %v\n", matchErr)
			return exitcode.CodeOf(matchErr)
		}
		code, wfErr := workflow.RunNodeDebug(ctx, workflow.NodeDebugOptions{
			Node:      nodeName,
			Runtime:   rt,
			Flags:     cmd.Flags,
			Streams:   streams,
			Echo:      echo,
			Executor:  e.opts.Executor,
			PrintOnly: cmd.Flags.PrintOnly,
		})
		if wfErr != nil {
			_, _ = fmt.Fprintf(e.opts.Stderr, "Error: %v\n", wfErr)
		}
		return code
	case syntax.KindExec:
		return e.runResource(ctx, cmd, rt, store, streams, echo)
	case syntax.KindResource:
		return e.runResource(ctx, cmd, rt, store, streams, echo)
	default:
		return exitcode.Usage
	}
}

func (e *engine) runResource(ctx context.Context, cmd syntax.ParsedCommand, rt config.Runtime, store *discovery.Store, streams runner.IO, echo runner.EchoOptions) int {
	resInfo, resWarn := e.resolveResourceInfo(ctx, rt, store, cmd.Resource, cmd.Flags.PrintOnly)
	if resWarn != "" {
		_, _ = fmt.Fprintln(e.opts.Stderr, resWarn)
	}

	if err := workflow.CheckActionSupport(cmd.Action, resInfo, cmd.Flags.AllowNodeDelete); err != nil {
		_, _ = fmt.Fprintf(e.opts.Stderr, "Error: %v\n", err)
		return exitcode.CodeOf(err)
	}

	sc := runner.ContextFlags{
		Kubeconfig:    rt.KubeconfigPath,
		Context:       rt.Context,
		Namespace:     rt.Namespace,
		AllNamespaces: rt.AllNamespaces,
		Namespaced:    resInfo.Namespaced,
	}

	target := cmd.Target
	fuzzyMatched := false

	// Resolve target safely using non-regex 4-tier matcher when a concrete target is requested.
	if target != "" && cmd.Action != syntax.ActionLike {
		resolved, err := e.resolveTarget(ctx, rt, store, resInfo, target, cmd.TargetExact, cmd.Flags.PrintOnly)
		if err != nil {
			_, _ = fmt.Fprintf(e.opts.Stderr, "Error: %v\n", err)
			return exitcode.CodeOf(err)
		}
		if resolved != target {
			fuzzyMatched = true
			_, _ = fmt.Fprintf(e.opts.Stderr, "→ matched %s %q -> %q\n", resInfo.QualifiedName(), target, resolved)
		}
		target = resolved
	}

	kArgs, err := runner.BuildResourceArgs(sc, resInfo.QualifiedName(), target, cmd.Action, cmd.Logs, cmd.Container, cmd.RawKubectlArgs)
	if err != nil {
		_, _ = fmt.Fprintf(e.opts.Stderr, "Error: %v\n", err)
		return exitcode.Usage
	}

	if cmd.Flags.PrintOnly {
		_, _ = fmt.Fprintln(e.opts.Stdout, runner.FormatCommand(rt.KubectlBin, kArgs))
		return exitcode.OK
	}

	// Confirmation guardrails for destructive actions.
	if cmd.Action.IsDestructive() {
		forceWarn := ""
		if cmd.Action == syntax.ActionForceDel {
			forceWarn = "force delete (--grace-period=0 --force)"
		}
		if err := workflow.Confirm(workflow.ConfirmRequest{
			Context:       rt.Context,
			Namespace:     rt.Namespace,
			Namespaced:    resInfo.Namespaced,
			Resource:      resInfo.QualifiedName(),
			Target:        target,
			Action:        cmd.Action,
			FuzzyMatched:  fuzzyMatched,
			Protected:     workflow.IsProtected(rt),
			ForceWarning:  forceWarn,
			Yes:           cmd.Flags.Yes,
			ConfirmTarget: cmd.Flags.ConfirmTarget,
			IsTTY:         streams.IsTTY,
			Stdin:         streams.Stdin,
			Stderr:        streams.Stderr,
		}); err != nil {
			_, _ = fmt.Fprintf(e.opts.Stderr, "Error: %v\n", err)
			return exitcode.CodeOf(err)
		}
	}

	if cmd.Action == syntax.ActionLike {
		runner.EmitCommandEcho(streams.Stderr, rt.KubectlBin, kArgs, echo)
		raw, errBuf, code, runErr := e.opts.Executor.RunCapture(ctx, rt.KubectlBin, kArgs)
		if runErr != nil {
			_, _ = fmt.Fprintf(e.opts.Stderr, "Error: %v\n", runErr)
			return exitcode.General
		}
		if code != 0 {
			if len(errBuf) > 0 {
				_, _ = streams.Stderr.Write(errBuf)
			}
			return code
		}
		_, _ = fmt.Fprint(streams.Stdout, runner.FilterTableLiteral(string(raw), cmd.Target))
		return exitcode.OK
	}

	runner.EmitCommandEcho(streams.Stderr, rt.KubectlBin, kArgs, echo)
	code, runErr := e.opts.Executor.Run(ctx, rt.KubectlBin, kArgs, streams)
	if runErr != nil {
		_, _ = fmt.Fprintf(e.opts.Stderr, "Error: %v\n", runErr)
		return exitcode.General
	}

	// Automatic bash -> sh fallback for default interactive exec when bash is absent (126/127).
	if cmd.Action == syntax.ActionExec && len(cmd.RawKubectlArgs) == 0 && (code == 126 || code == 127) {
		_, _ = fmt.Fprintf(streams.Stderr, "ℹ /bin/bash failed (exit %d); retrying with /bin/sh\n", code)
		shArgs, shErr := runner.BuildResourceArgs(sc, resInfo.QualifiedName(), target, cmd.Action, nil, cmd.Container, []string{"/bin/sh"})
		if shErr == nil {
			runner.EmitCommandEcho(streams.Stderr, rt.KubectlBin, shArgs, echo)
			code, runErr = e.opts.Executor.Run(ctx, rt.KubectlBin, shArgs, streams)
			if runErr != nil {
				_, _ = fmt.Fprintf(e.opts.Stderr, "Error: %v\n", runErr)
				return exitcode.General
			}
		}
	}

	return code
}

func (e *engine) resolveResourceInfo(ctx context.Context, rt config.Runtime, store *discovery.Store, token string, printOnly bool) (syntax.ResourceInfo, string) {
	ck := discovery.ClusterKey(rt.APIServer, rt.Context)
	if snap, fresh := store.LoadDiscovery(ck, rt.DiscoveryTTL); snap != nil && (fresh || printOnly) {
		if res := discovery.ResolveResource(token, snap.Resources); res.Found {
			return res.Info, res.Warning
		}
	}
	if !printOnly {
		if fetcher, ok := e.makeFetcher(rt); ok {
			tCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			res, err := fetcher.Fetch(tCtx, ck, nil)
			cancel()
			if err == nil && len(res.Snapshot.Resources) > 0 {
				_ = store.SaveDiscovery(res.Snapshot)
				if resolved := discovery.ResolveResource(token, res.Snapshot.Resources); resolved.Found {
					return resolved.Info, resolved.Warning
				}
			}
		}
	}
	if b, ok := syntax.LookupBuiltin(token); ok {
		return b, ""
	}
	// Unknown CRD token without discovery cache: pass verbatim, default namespaced.
	return syntax.ResourceInfo{
		Name:       syntax.LegacyAlias(token),
		Namespaced: true,
	}, ""
}

func (e *engine) resolveTarget(ctx context.Context, rt config.Runtime, store *discovery.Store, res syntax.ResourceInfo, query string, exactOnly, printOnly bool) (string, error) {
	if exactOnly || printOnly {
		return query, nil
	}
	fetcher, ok := e.makeFetcher(rt)
	if !ok {
		return query, nil
	}
	ns := rt.Namespace
	if !res.Namespaced {
		ns = ""
	}
	tCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	names, err := fetcher.ListObjects(tCtx, res, ns)
	cancel()
	if err != nil {
		if errors.Is(err, discovery.ErrListForbidden) {
			_, _ = fmt.Fprintf(e.opts.Stderr, "⚠ list forbidden for %s; passing %q directly to kubectl.\n", res.QualifiedName(), query)
			return query, nil
		}
		// Keep single-target direct lookup usable if object listing fails transiently.
		return query, nil
	}

	ck := discovery.ClusterKey(rt.APIServer, rt.Context)
	objKey := discovery.ObjectCacheKey(ck, ns, res.QualifiedName())
	_ = store.SaveObjects(objKey, names)

	m := matcher.Match(query, names, exactOnly)
	return workflow.EnforceMatchResult(query, res.QualifiedName(), m)
}

func (e *engine) runCache(ctx context.Context, sub string, rt config.Runtime, store *discovery.Store) int {
	ck := discovery.ClusterKey(rt.APIServer, rt.Context)
	switch sub {
	case "clear":
		if err := store.Clear(); err != nil {
			_, _ = fmt.Fprintf(e.opts.Stderr, "Error: %v\n", err)
			return exitcode.General
		}
		_, _ = fmt.Fprintf(e.opts.Stdout, "Cache cleared (%s).\n", store.ActiveDir())
		return exitcode.OK
	case "info":
		snap, fresh := store.LoadDiscovery(ck, rt.DiscoveryTTL)
		dir := store.ActiveDir()
		if dir == "" {
			dir = "<memory-only>"
		}
		_, _ = fmt.Fprintf(e.opts.Stdout, "CacheDir: %s\nContext: %s\nClusterKey: %s\n", dir, rt.Context, ck)
		if snap == nil {
			_, _ = fmt.Fprintln(e.opts.Stdout, "Discovery: empty")
		} else {
			_, _ = fmt.Fprintf(e.opts.Stdout, "Discovery: %d resources (%s, fresh=%v, fetched=%s)\n",
				len(snap.Resources), snap.Protocol, fresh, snap.FetchedAt.Format(time.RFC3339))
		}
		return exitcode.OK
	case "refresh":
		fetcher, ok := e.makeFetcher(rt)
		if !ok {
			_, _ = fmt.Fprintln(e.opts.Stderr, "Error: no valid kubeconfig cluster found to refresh discovery cache")
			return exitcode.General
		}
		prev, _ := store.LoadDiscovery(ck, rt.DiscoveryTTL)
		res, err := fetcher.Fetch(ctx, ck, prev)
		if err != nil {
			_, _ = fmt.Fprintf(e.opts.Stderr, "Error: %v\n", err)
			return exitcode.General
		}
		for _, w := range res.Warnings {
			_, _ = fmt.Fprintln(e.opts.Stderr, "⚠", w)
		}
		if err := store.SaveDiscovery(res.Snapshot); err != nil {
			_, _ = fmt.Fprintf(e.opts.Stderr, "Error: %v\n", err)
			return exitcode.General
		}
		_, _ = fmt.Fprintf(e.opts.Stdout, "Discovery refreshed: %d resources (%s, notModified=%v)\n",
			len(res.Snapshot.Resources), res.Snapshot.Protocol, res.NotModified)
		return exitcode.OK
	default:
		return exitcode.Usage
	}
}

func (e *engine) makeFetcher(rt config.Runtime) (*discovery.Fetcher, bool) {
	if e.opts.NewFetcher != nil {
		return e.opts.NewFetcher(rt)
	}
	if rt.APIServer == "" {
		return nil, false
	}
	loadingRules := clientcmd.NewDefaultClientConfigLoadingRules()
	if rt.KubeconfigPath != "" {
		loadingRules.Precedence = strings.Split(rt.KubeconfigPath, string(os.PathListSeparator))
	}
	overrides := &clientcmd.ConfigOverrides{}
	if rt.Context != "" {
		overrides.CurrentContext = rt.Context
	}
	restCfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loadingRules, overrides).ClientConfig()
	if err != nil {
		return nil, false
	}
	client, err := rest.HTTPClientFor(restCfg)
	if err != nil {
		return nil, false
	}
	return &discovery.Fetcher{BaseURL: restCfg.Host, Client: client}, true
}

func (e *engine) runComplete(ctx context.Context, args []string) int {
	// Strip leading global flags (-n/--namespace, --context, --kubeconfig) before splitting prev/toComplete.
	flags, rest := parseLeadingCompletionFlags(args)

	// Cobra __complete convention: last arg is toComplete prefix.
	var prev []string
	var toComplete string
	if len(rest) > 0 {
		prev = rest[:len(rest)-1]
		toComplete = rest[len(rest)-1]
	}

	rt, _ := config.Resolve(config.ResolveOptions{Flags: flags, Getenv: e.opts.Getenv})
	store := discovery.NewStore(rt.CacheDir)
	provider := completion.Provider{
		Store:     store,
		Runtime:   rt,
		HardLimit: 300 * time.Millisecond,
		Lister: func(lCtx context.Context, res syntax.ResourceInfo, ns string) ([]string, error) {
			f, ok := e.makeFetcher(rt)
			if !ok {
				return nil, fmt.Errorf("no cluster")
			}
			return f.ListObjects(lCtx, res, ns)
		},
	}

	items, dir := provider.Complete(ctx, prev, toComplete)
	for _, it := range items {
		_, _ = fmt.Fprintln(e.opts.Stdout, it)
	}
	_, _ = fmt.Fprintf(e.opts.Stdout, ":%d\n", dir)
	return exitcode.OK
}

func parseLeadingCompletionFlags(args []string) (syntax.Flags, []string) {
	var f syntax.Flags
	var rest []string
	for i := 0; i < len(args); i++ {
		tok := args[i]
		switch {
		case tok == "-n" || tok == "--namespace":
			if i+1 < len(args) {
				i++
				f.Namespace = args[i]
			}
		case strings.HasPrefix(tok, "--namespace="):
			f.Namespace = strings.TrimPrefix(tok, "--namespace=")
		case strings.HasPrefix(tok, "-n") && len(tok) > 2:
			f.Namespace = strings.TrimPrefix(tok, "-n")
		case tok == "--context":
			if i+1 < len(args) {
				i++
				f.Context = args[i]
			}
		case strings.HasPrefix(tok, "--context="):
			f.Context = strings.TrimPrefix(tok, "--context=")
		case tok == "--kubeconfig":
			if i+1 < len(args) {
				i++
				f.Kubeconfig = args[i]
			}
		case strings.HasPrefix(tok, "--kubeconfig="):
			f.Kubeconfig = strings.TrimPrefix(tok, "--kubeconfig=")
		default:
			rest = append(rest, tok)
		}
	}
	return f, rest
}

func (e *engine) printCompletion(shell string) int {
	root := &cobra.Command{Use: e.displayName}
	if strings.Contains(e.displayName, " ") {
		root.Use = "kubectl-kf"
	}
	var err error
	switch shell {
	case "bash":
		err = root.GenBashCompletionV2(e.opts.Stdout, true)
	case "zsh":
		err = root.GenZshCompletion(e.opts.Stdout)
	case "fish":
		err = root.GenFishCompletion(e.opts.Stdout, true)
	default:
		return exitcode.Usage
	}
	if err != nil {
		_, _ = fmt.Fprintf(e.opts.Stderr, "Error: %v\n", err)
		return exitcode.General
	}
	return exitcode.OK
}
