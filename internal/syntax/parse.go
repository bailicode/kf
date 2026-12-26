package syntax

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/bailicode/kf/internal/exitcode"
)

var actionAliases = map[string]Action{
	"ls":       ActionList,
	"list":     ActionList,
	"w":        ActionWide,
	"wide":     ActionWide,
	"ww":       ActionWatch,
	"watch":    ActionWatch,
	"desc":     ActionDescribe,
	"describe": ActionDescribe,
	"y":        ActionYAML,
	"yaml":     ActionYAML,
	"yml":      ActionYAML,
	"json":     ActionJSON,
	"log":      ActionLogs,
	"logs":     ActionLogs,
	"tail":     ActionTail,
	"tailf":    ActionTailf,
	"e":        ActionExec,
	"exec":     ActionExec,
	"edit":     ActionEdit,
	"restart":  ActionRestart,
	"del":      ActionDelete,
	"delete":   ActionDelete,
	"rm":       ActionForceDel,
	"like":     ActionLike,
}

var listModifierActions = map[string]Action{
	"ls":    ActionList,
	"list":  ActionList,
	"w":     ActionWide,
	"wide":  ActionWide,
	"ww":    ActionWatch,
	"watch": ActionWatch,
}

var specialCommands = []string{
	"apply", "exec", "x", "node-debug", "clean", "cache", "completion", "version", "help",
}

// SpecialCommands returns canonical top-level special command names for completion.
func SpecialCommands() []string {
	out := make([]string, len(specialCommands))
	copy(out, specialCommands)
	return out
}

// SupportedActions returns canonical action tokens for help and error messages.
func SupportedActions() []string {
	return []string{
		"ls", "w", "ww", "desc", "yaml", "json",
		"logs", "tail", "tailf", "exec", "edit",
		"restart", "del", "rm", "like",
	}
}

// Parse parses kf command-line arguments according to the postfix EBNF grammar.
func Parse(args []string) (ParsedCommand, error) {
	var cmd ParsedCommand

	head := args
	for i, tok := range args {
		if tok == "--" {
			head = args[:i]
			cmd.RawKubectlArgs = append([]string(nil), args[i+1:]...)
			break
		}
	}

	pos, flags, err := parseFlags(head)
	if err != nil {
		return ParsedCommand{}, exitcode.Wrap(exitcode.Usage, err)
	}
	cmd.Flags = flags

	if len(pos) == 0 {
		cmd.Kind = KindHelp
		return cmd, nil
	}

	first := strings.ToLower(pos[0])
	switch first {
	case "help", "h":
		cmd.Kind = KindHelp
		return cmd, nil
	case "version":
		if len(pos) > 1 {
			return ParsedCommand{}, exitcode.Wrap(exitcode.Usage, fmt.Errorf("version accepts no extra arguments"))
		}
		cmd.Kind = KindVersion
		return cmd, nil
	case "apply", "p":
		if len(pos) < 2 {
			return ParsedCommand{}, exitcode.Wrap(exitcode.Usage, fmt.Errorf("apply requires a file path or manifest name"))
		}
		if len(pos) > 2 {
			return ParsedCommand{}, exitcode.Wrap(exitcode.Usage, fmt.Errorf("apply accepts exactly one file path or name"))
		}
		cmd.Kind = KindApply
		cmd.Target = pos[1]
		return cmd, nil
	case "exec", "e":
		if len(pos) < 2 {
			return ParsedCommand{}, exitcode.Wrap(exitcode.Usage, fmt.Errorf("exec requires a pod target"))
		}
		if len(pos) > 3 {
			return ParsedCommand{}, exitcode.Wrap(exitcode.Usage, fmt.Errorf("exec accepts <pod> [container] (use -- for custom command)"))
		}
		cmd.Kind = KindExec
		cmd.Resource = "pods"
		cmd.Target, cmd.TargetExact = unescapeTarget(pos[1], flags.Exact)
		cmd.Action = ActionExec
		if len(pos) == 3 {
			cmd.Container = pos[2]
		}
		return cmd, nil
	case "x", "node-debug":
		if len(pos) < 2 {
			return ParsedCommand{}, exitcode.Wrap(exitcode.Usage, fmt.Errorf("node-debug requires a node target"))
		}
		if len(pos) > 2 {
			return ParsedCommand{}, exitcode.Wrap(exitcode.Usage, fmt.Errorf("node-debug accepts exactly one node target"))
		}
		cmd.Kind = KindNodeDebug
		cmd.Resource = "nodes"
		cmd.Target, cmd.TargetExact = unescapeTarget(pos[1], flags.Exact)
		return cmd, nil
	case "clean", "c":
		if len(pos) > 2 {
			return ParsedCommand{}, exitcode.Wrap(exitcode.Usage, fmt.Errorf("clean accepts at most one namespace argument"))
		}
		cmd.Kind = KindClean
		if len(pos) == 2 {
			cmd.Target = pos[1]
		}
		return cmd, nil
	case "cache":
		cmd.Kind = KindCache
		if len(pos) == 1 {
			cmd.SubAction = "info"
			return cmd, nil
		}
		sub := strings.ToLower(pos[1])
		switch sub {
		case "refresh", "clear", "info":
			if len(pos) > 2 {
				return ParsedCommand{}, exitcode.Wrap(exitcode.Usage, fmt.Errorf("cache %s accepts no extra arguments", sub))
			}
			cmd.SubAction = sub
			return cmd, nil
		default:
			return ParsedCommand{}, exitcode.Wrap(exitcode.Usage, fmt.Errorf("unknown cache subcommand %q (expected refresh, clear, or info)", pos[1]))
		}
	case "completion":
		if len(pos) != 2 {
			return ParsedCommand{}, exitcode.Wrap(exitcode.Usage, fmt.Errorf("completion requires one shell: bash, zsh, or fish"))
		}
		shell := strings.ToLower(pos[1])
		switch shell {
		case "bash", "zsh", "fish":
			cmd.Kind = KindCompletion
			cmd.SubAction = shell
			return cmd, nil
		default:
			return ParsedCommand{}, exitcode.Wrap(exitcode.Usage, fmt.Errorf("unsupported shell %q (expected bash, zsh, or fish)", pos[1]))
		}
	}

	cmd.Kind = KindResource
	cmd.Resource = pos[0]

	if len(pos) == 1 {
		cmd.Action = ActionList
		return cmd, nil
	}

	second := pos[1]
	// Ambiguity rule: if only 2 positional tokens and the 2nd is a list modifier
	// without "@" or "--exact", treat it as a list modifier action.
	if len(pos) == 2 && !flags.Exact && !strings.HasPrefix(second, "@") {
		if mod, ok := listModifierActions[strings.ToLower(second)]; ok {
			cmd.Action = mod
			return cmd, nil
		}
	}

	cmd.Target, cmd.TargetExact = unescapeTarget(second, flags.Exact)
	if len(pos) == 2 {
		cmd.Action = ActionList
		return cmd, nil
	}

	actionTok := strings.ToLower(pos[2])
	action, ok := actionAliases[actionTok]
	if !ok {
		return ParsedCommand{}, exitcode.Wrap(exitcode.Usage,
			fmt.Errorf("unknown action %q (supported: %s)", pos[2], strings.Join(SupportedActions(), ", ")))
	}
	cmd.Action = action
	cmd.ActionArgs = append([]string(nil), pos[3:]...)

	switch action {
	case ActionLogs, ActionTail, ActionTailf:
		spec, err := ParseLogsArgs(action, cmd.ActionArgs)
		if err != nil {
			return ParsedCommand{}, exitcode.Wrap(exitcode.Usage, err)
		}
		cmd.Logs = spec
	case ActionExec:
		if len(cmd.ActionArgs) > 1 {
			return ParsedCommand{}, exitcode.Wrap(exitcode.Usage, fmt.Errorf("exec accepts at most one container name (use -- for custom command)"))
		}
		if len(cmd.ActionArgs) == 1 {
			cmd.Container = cmd.ActionArgs[0]
		}
	case ActionLike:
		// Target is the literal search keyword; extra args are disallowed.
		if len(cmd.ActionArgs) > 0 {
			return ParsedCommand{}, exitcode.Wrap(exitcode.Usage, fmt.Errorf("like accepts a single keyword before the action"))
		}
	default:
		if len(cmd.ActionArgs) > 0 {
			return ParsedCommand{}, exitcode.Wrap(exitcode.Usage, fmt.Errorf("action %q does not accept extra arguments (use -- to pass kubectl flags)", pos[2]))
		}
	}

	return cmd, nil
}

// ParseLogsArgs parses shorthand words and native kubectl log flags after logs/tail/tailf.
func ParseLogsArgs(action Action, args []string) (*LogsSpec, error) {
	spec := &LogsSpec{}
	switch action {
	case ActionTail:
		spec.HasTail = true
		spec.TailLines = 50
	case ActionTailf:
		spec.Follow = true
		spec.HasTail = true
		spec.TailLines = 15
	}

	for i := 0; i < len(args); i++ {
		tok := args[i]
		switch {
		case tok == "-f" || tok == "--follow":
			spec.Follow = true
		case tok == "-p" || tok == "--previous":
			spec.Previous = true
		case tok == "--timestamps":
			spec.Timestamps = true
		case tok == "--all-containers":
			spec.AllContainers = true
		case tok == "--prefix":
			spec.Prefix = true
		case tok == "-c" || tok == "--container":
			if i+1 >= len(args) {
				return nil, fmt.Errorf("flag %s requires a container name", tok)
			}
			i++
			spec.Container = args[i]
		case strings.HasPrefix(tok, "--container="):
			spec.Container = strings.TrimPrefix(tok, "--container=")
		case tok == "--since":
			if i+1 >= len(args) {
				return nil, fmt.Errorf("flag --since requires a duration")
			}
			i++
			spec.Since = args[i]
		case strings.HasPrefix(tok, "--since="):
			spec.Since = strings.TrimPrefix(tok, "--since=")
		case tok == "--tail":
			if i+1 >= len(args) {
				return nil, fmt.Errorf("flag --tail requires a line count")
			}
			i++
			n, err := parsePositiveInt(args[i])
			if err != nil {
				return nil, fmt.Errorf("invalid --tail value %q: %w", args[i], err)
			}
			spec.HasTail = true
			spec.TailLines = n
		case strings.HasPrefix(tok, "--tail="):
			val := strings.TrimPrefix(tok, "--tail=")
			n, err := parsePositiveInt(val)
			if err != nil {
				return nil, fmt.Errorf("invalid --tail value %q: %w", val, err)
			}
			spec.HasTail = true
			spec.TailLines = n
		case strings.HasPrefix(tok, "-"):
			spec.ExtraFlags = append(spec.ExtraFlags, tok)
		case tok == "p" && !spec.Previous:
			spec.Previous = true
		default:
			if n, err := parsePositiveInt(tok); err == nil {
				spec.HasTail = true
				spec.TailLines = n
				continue
			}
			if spec.Container == "" {
				spec.Container = tok
				continue
			}
			return nil, fmt.Errorf("unexpected log argument %q", tok)
		}
	}

	return spec, nil
}

func parsePositiveInt(s string) (int, error) {
	if s == "" {
		return 0, fmt.Errorf("empty number")
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("not a positive integer")
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("invalid integer")
	}
	return n, nil
}

func unescapeTarget(tok string, exactFlag bool) (target string, exact bool) {
	if strings.HasPrefix(tok, "@") && len(tok) > 1 {
		return strings.TrimPrefix(tok, "@"), true
	}
	return tok, exactFlag
}

func parseFlags(args []string) ([]string, Flags, error) {
	var pos []string
	var f Flags

	takeValue := func(i int, flagName string) (string, int, error) {
		if i+1 >= len(args) {
			return "", i, fmt.Errorf("flag %s requires a value", flagName)
		}
		return args[i+1], i + 1, nil
	}

	for i := 0; i < len(args); i++ {
		tok := args[i]

		// Inside a logs/tail/tailf action, forward log-specific flags untouched to action parsing.
		if len(pos) >= 3 && isLogActionToken(pos[2]) && strings.HasPrefix(tok, "-") && !isGlobalFlagToken(tok) {
			pos = append(pos, tok)
			if tok == "-c" || tok == "--container" || tok == "--since" || tok == "--tail" {
				if i+1 < len(args) {
					i++
					pos = append(pos, args[i])
				}
			}
			continue
		}

		switch {
		case tok == "-n" || tok == "--namespace":
			v, ni, err := takeValue(i, tok)
			if err != nil {
				return nil, f, err
			}
			f.Namespace = v
			i = ni
		case strings.HasPrefix(tok, "--namespace="):
			f.Namespace = strings.TrimPrefix(tok, "--namespace=")
		case strings.HasPrefix(tok, "-n") && len(tok) > 2:
			f.Namespace = strings.TrimPrefix(tok, "-n")
		case tok == "--context":
			v, ni, err := takeValue(i, tok)
			if err != nil {
				return nil, f, err
			}
			f.Context = v
			i = ni
		case strings.HasPrefix(tok, "--context="):
			f.Context = strings.TrimPrefix(tok, "--context=")
		case tok == "-A" || tok == "--all-namespaces":
			f.AllNamespaces = true
		case tok == "--show-cmd":
			f.ShowCmd = true
		case tok == "--print-only":
			f.PrintOnly = true
		case tok == "-q" || tok == "--quiet":
			f.Quiet = true
		case tok == "--plain":
			f.Plain = true
		case tok == "--exact":
			f.Exact = true
		case tok == "-y" || tok == "--yes":
			f.Yes = true
		case tok == "--legacy-nsenter":
			f.LegacyNsenter = true
		case tok == "--include-terminating":
			f.IncludeTerminating = true
		case tok == "--allow-node-delete":
			f.AllowNodeDelete = true
		case tok == "--kubectl-bin":
			v, ni, err := takeValue(i, tok)
			if err != nil {
				return nil, f, err
			}
			f.KubectlBin = v
			i = ni
		case strings.HasPrefix(tok, "--kubectl-bin="):
			f.KubectlBin = strings.TrimPrefix(tok, "--kubectl-bin=")
		case tok == "--kubeconfig":
			v, ni, err := takeValue(i, tok)
			if err != nil {
				return nil, f, err
			}
			f.Kubeconfig = v
			i = ni
		case strings.HasPrefix(tok, "--kubeconfig="):
			f.Kubeconfig = strings.TrimPrefix(tok, "--kubeconfig=")
		case tok == "--confirm-target":
			v, ni, err := takeValue(i, tok)
			if err != nil {
				return nil, f, err
			}
			f.ConfirmTarget = v
			i = ni
		case strings.HasPrefix(tok, "--confirm-target="):
			f.ConfirmTarget = strings.TrimPrefix(tok, "--confirm-target=")
		case tok == "--debug-ns":
			v, ni, err := takeValue(i, tok)
			if err != nil {
				return nil, f, err
			}
			f.DebugNS = v
			i = ni
		case strings.HasPrefix(tok, "--debug-ns="):
			f.DebugNS = strings.TrimPrefix(tok, "--debug-ns=")
		case tok == "--image":
			v, ni, err := takeValue(i, tok)
			if err != nil {
				return nil, f, err
			}
			f.Image = v
			i = ni
		case strings.HasPrefix(tok, "--image="):
			f.Image = strings.TrimPrefix(tok, "--image=")
		case strings.HasPrefix(tok, "-") && len(tok) > 1:
			return nil, f, fmt.Errorf("unknown flag %q", tok)
		default:
			pos = append(pos, tok)
		}
	}

	return pos, f, nil
}

func isLogActionToken(tok string) bool {
	switch strings.ToLower(tok) {
	case "log", "logs", "tail", "tailf":
		return true
	default:
		return false
	}
}

func isGlobalFlagToken(tok string) bool {
	name := tok
	if idx := strings.IndexByte(tok, '='); idx >= 0 {
		name = tok[:idx]
	}
	switch name {
	case "-n", "--namespace", "--context", "-A", "--all-namespaces",
		"--show-cmd", "--print-only", "-q", "--quiet", "--plain", "--exact",
		"--kubectl-bin", "--kubeconfig", "-y", "--yes", "--confirm-target",
		"--debug-ns", "--legacy-nsenter", "--image",
		"--include-terminating", "--allow-node-delete":
		return true
	default:
		return false
	}
}
