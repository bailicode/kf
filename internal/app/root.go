package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/bailicode/kf/internal/config"
	"github.com/bailicode/kf/internal/discovery"
	"github.com/bailicode/kf/internal/exitcode"
	"github.com/bailicode/kf/internal/runner"
	"github.com/spf13/cobra"
)

// Options configures I/O streams, invocation identity, and injectable collaborators.
type Options struct {
	Argv0      string
	Stdin      io.Reader
	Stdout     io.Writer
	Stderr     io.Writer
	IsTTY      *bool
	Getenv     func(string) string
	Executor   runner.Executor
	NewFetcher func(rt config.Runtime) (*discovery.Fetcher, bool)
}

type engine struct {
	opts        Options
	displayName string
	isPlugin    bool
	isTTY       bool
}

func (e *engine) getenv(key string) string {
	if e.opts.Getenv != nil {
		return e.opts.Getenv(key)
	}
	return os.Getenv(key)
}

// NewRootCmd constructs a metadata Cobra command (retained for clean help/plugin metadata tests).
func NewRootCmd(opts Options) *cobra.Command {
	displayName, isPlugin := DetectInvocationName(opts.Argv0)
	cmd := &cobra.Command{
		Use:           displayName,
		Short:         "Fast, flow-preserving Kubernetes CLI with postfix action grammar",
		SilenceUsage:  true,
		SilenceErrors: true,
		CompletionOptions: cobra.CompletionOptions{
			DisableDefaultCmd: true,
		},
	}
	if isPlugin {
		cmd.SetUsageTemplate(pluginUsageTemplate(displayName))
	}
	cmd.Flags().BoolP("version", "v", false, "Print version information")
	cmd.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "Print version information",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(c.OutOrStdout(), VersionString(displayName))
			return err
		},
	})
	return cmd
}

// Run executes kf using the postfix grammar parser and returns a stable exit code.
func Run(ctx context.Context, args []string, opts Options) int {
	if opts.Stdin == nil {
		opts.Stdin = os.Stdin
	}
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}
	if opts.Executor == nil {
		opts.Executor = runner.ExecRunner{}
	}

	isTTY := runner.IsWriterTTY(opts.Stderr)
	if opts.IsTTY != nil {
		isTTY = *opts.IsTTY
	}
	displayName, isPlugin := DetectInvocationName(opts.Argv0)

	e := &engine{
		opts:        opts,
		displayName: displayName,
		isPlugin:    isPlugin,
		isTTY:       isTTY,
	}

	if len(args) == 1 && (args[0] == "-v" || args[0] == "--version") {
		_, _ = fmt.Fprintln(opts.Stdout, VersionString(displayName))
		return exitcode.OK
	}
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		return e.printHelp()
	}
	if len(args) >= 1 && (args[0] == "__complete" || args[0] == "__completeNoDesc") {
		return e.runComplete(ctx, args[1:])
	}

	return e.dispatch(ctx, args)
}

func (e *engine) printHelp() int {
	name := e.displayName
	text := fmt.Sprintf(`Fast, flow-preserving Kubernetes CLI with postfix action grammar

Usage:
  %s [flags] <resource> [target] [action] [args...] [-- kubectl-args...]
  %s [command]

Available Commands:
  apply, p      Diff, dry-run, confirm, and apply a manifest
  cache         Manage local discovery cache (refresh, clear, info)
  clean, c      Summarize or clean abnormal pods (skips Terminating by default)
  completion    Generate shell completion script (bash, zsh, fish)
  exec, e       Exec into a pod container (bash -> sh fallback)
  help          Help about any command
  version       Print version information
  x, node-debug Debug a node (kubectl debug --profile=sysadmin / legacy nsenter)

Postfix Actions:
  ls, w, ww, desc, yaml, json, like, logs, tail, tailf, exec, edit, restart, del, rm

Flags:
  -A, --all-namespaces      List resources across all namespaces
      --allow-node-delete   Allow deleting Node objects
      --confirm-target      Exact target name for protected contexts
      --context string      Override kubeconfig context
      --debug-ns string     Namespace for node debug pods
      --exact               Disable fuzzy matching for target
  -h, --help                help for %s
      --image string        Debug container image (overrides KF_IMAGE)
      --include-terminating Include Terminating pods in clean
      --kubeconfig string   Path to kubeconfig file
      --kubectl-bin string  Path to kubectl binary (overrides KF_KUBECTL)
      --legacy-nsenter      Use legacy privileged nsenter pod for node-debug
  -n, --namespace string    Override namespace
      --plain               Disable ANSI styling on stderr echo
      --print-only          Print equivalent kubectl command without executing
  -q, --quiet               Suppress stderr command echo
      --show-cmd            Force stderr command echo on non-TTY
  -v, --version             Print version information
  -y, --yes                 Skip regular confirmation prompts

Use "%s [command] --help" for more information about a command.
`, name, name, name, name)
	_, _ = fmt.Fprint(e.opts.Stdout, text)
	return exitcode.OK
}

func pluginUsageTemplate(displayName string) string {
	return strings.ReplaceAll(`Usage:{{if .Runnable}}
  {{.UseLine}}{{end}}{{if .HasAvailableSubCommands}}
  {{.CommandPath}} [command]{{end}}{{if .HasAvailableSubCommands}}

Available Commands:{{range .Commands}}{{if .IsAvailableCommand}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{if .HasAvailableLocalFlags}}

Flags:
{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}
`, "{{.CommandPath}}", displayName)
}
