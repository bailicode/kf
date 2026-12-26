// Package app assembles the kf CLI root command and invocation metadata.
package app

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Build metadata injected via -ldflags at release time.
var (
	Version   = "dev"
	Commit    = "none"
	BuildDate = "unknown"
)

// DetectInvocationName derives the user-facing command name from argv0 and
// reports whether the binary was invoked as a kubectl plugin (kubectl-*).
func DetectInvocationName(argv0 string) (displayName string, isKubectlPlugin bool) {
	base := extractBaseName(argv0)
	if base == "" {
		return "kf", false
	}

	if strings.HasSuffix(strings.ToLower(base), ".exe") {
		base = base[:len(base)-4]
	}
	if base == "" {
		return "kf", false
	}

	if strings.HasPrefix(base, "kubectl-") && len(base) > len("kubectl-") {
		sub := strings.TrimPrefix(base, "kubectl-")
		// Follow kubectl plugin naming rules: "-" separates subcommands, "_" represents literal "-".
		sub = strings.ReplaceAll(sub, "-", " ")
		sub = strings.ReplaceAll(sub, "_", "-")
		return "kubectl " + sub, true
	}

	return base, false
}

func extractBaseName(argv0 string) string {
	trimmed := strings.TrimSpace(argv0)
	if trimmed == "" {
		return ""
	}
	// Handle both POSIX and Windows separators regardless of the host OS.
	normalized := strings.ReplaceAll(trimmed, `\`, "/")
	base := filepath.Base(normalized)
	if base == "." || base == "/" {
		return ""
	}
	return base
}

// VersionString formats a plain-text, ANSI-free version line.
func VersionString(displayName string) string {
	if strings.TrimSpace(displayName) == "" {
		displayName = "kf"
	}
	return fmt.Sprintf("%s version %s (commit: %s, built: %s)", displayName, Version, Commit, BuildDate)
}
