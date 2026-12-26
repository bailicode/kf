// Package runner builds and delegates commands transparently to the host kubectl binary.
package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// IO bundles streams passed to delegated kubectl processes.
type IO struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	IsTTY  bool
}

// Executor executes kubectl commands either streaming stdio or capturing stdout.
type Executor interface {
	Run(ctx context.Context, bin string, args []string, streams IO) (int, error)
	RunCapture(ctx context.Context, bin string, args []string) (stdout, stderr []byte, exitCode int, err error)
}

// ExecRunner is the production Executor backed by os/exec.
type ExecRunner struct{}

// Run executes bin directly with inherited stdin/stdout/stderr and returns the exact exit code.
func (ExecRunner) Run(ctx context.Context, bin string, args []string, streams IO) (int, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = streams.Stdin
	cmd.Stdout = streams.Stdout
	cmd.Stderr = streams.Stderr

	err := cmd.Run()
	if err == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), nil
	}
	return 1, fmt.Errorf("execute %s: %w", bin, err)
}

// RunCapture executes bin and captures stdout and stderr separately.
func (ExecRunner) RunCapture(ctx context.Context, bin string, args []string) ([]byte, []byte, int, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf

	err := cmd.Run()
	if err == nil {
		return outBuf.Bytes(), errBuf.Bytes(), 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return outBuf.Bytes(), errBuf.Bytes(), exitErr.ExitCode(), nil
	}
	return outBuf.Bytes(), errBuf.Bytes(), 1, fmt.Errorf("execute %s: %w", bin, err)
}

// FormatCommand formats bin and args as a copy-pasteable shell command string.
func FormatCommand(bin string, args []string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, shellQuote(bin))
	for _, a := range args {
		parts = append(parts, shellQuote(a))
	}
	return strings.Join(parts, " ")
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	if !strings.ContainsAny(s, " \t\n'\"\\$`!&;|<>()*?[]{}#~") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// EchoOptions controls how the equivalent kubectl command is printed to stderr.
type EchoOptions struct {
	Quiet   bool
	ShowCmd bool
	Plain   bool
	IsTTY   bool
	NoColor bool
}

// EmitCommandEcho prints the equivalent kubectl command exclusively to stderr.
func EmitCommandEcho(stderr io.Writer, bin string, args []string, opts EchoOptions) {
	if stderr == nil || opts.Quiet {
		return
	}
	if !opts.IsTTY && !opts.ShowCmd {
		return
	}
	line := "→ " + FormatCommand(bin, args)
	if opts.IsTTY && !opts.Plain && !opts.NoColor {
		_, _ = fmt.Fprintf(stderr, "\x1b[2m%s\x1b[0m\n", line)
		return
	}
	_, _ = fmt.Fprintln(stderr, line)
}

// FilterTableLiteral keeps the header line and lines containing keyword (case-insensitive literal match).
func FilterTableLiteral(raw, keyword string) string {
	if raw == "" {
		return ""
	}
	lines := strings.Split(strings.TrimRight(raw, "\r\n"), "\n")
	if len(lines) == 0 {
		return ""
	}
	needle := strings.ToLower(keyword)
	var out []string
	out = append(out, strings.TrimRight(lines[0], "\r"))
	for _, line := range lines[1:] {
		clean := strings.TrimRight(line, "\r")
		if strings.Contains(strings.ToLower(clean), needle) {
			out = append(out, clean)
		}
	}
	return strings.Join(out, "\n") + "\n"
}

// IsWriterTTY reports whether w is an interactive terminal character device.
func IsWriterTTY(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}
