// Package config resolves kubeconfig context, environment overrides, and optional XDG config.yaml.
package config

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/bailicode/kf/internal/syntax"
	"gopkg.in/yaml.v3"
	"k8s.io/client-go/tools/clientcmd"
)

const (
	DefaultDebugImage     = "alpine:3.20"
	DefaultDiscoveryTTL   = 10 * time.Minute
	DefaultObjectCacheTTL = 15 * time.Second
)

// FileConfig represents the optional $XDG_CONFIG_HOME/kf/config.yaml schema.
type FileConfig struct {
	ProtectedContexts []string `yaml:"protectedContexts"`
	DebugImage        string   `yaml:"debugImage"`
	DebugNamespace    string   `yaml:"debugNamespace"`
	KubectlBin        string   `yaml:"kubectlBin"`
	Quiet             bool     `yaml:"quiet"`
	DiscoveryTTL      string   `yaml:"discoveryTTL"`
	ObjectCacheTTL    string   `yaml:"objectCacheTTL"`
}

// Runtime holds the fully resolved execution context for a single invocation.
type Runtime struct {
	KubeconfigPath      string
	Context             string
	APIServer           string
	KubeconfigNamespace string
	Namespace           string
	AllNamespaces       bool
	KubectlBin          string
	DebugImage          string
	DebugNamespace      string
	ProtectedContexts   []string
	Quiet               bool
	DiscoveryTTL        time.Duration
	ObjectCacheTTL      time.Duration
	CacheDir            string
	ConfigPath          string
	Warnings            []string
}

// ResolveOptions configures environment access for Resolve (facilitating isolated tests).
type ResolveOptions struct {
	Flags  syntax.Flags
	Getenv func(string) string
}

// Resolve builds the Runtime from flags, environment variables, optional config.yaml, and kubeconfig.
func Resolve(opts ResolveOptions) (Runtime, error) {
	getenv := opts.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}

	cfgPath := resolveConfigPath(getenv)
	fileCfg, err := LoadFileConfig(cfgPath)
	if err != nil {
		return Runtime{}, err
	}

	rt := Runtime{
		ConfigPath:        cfgPath,
		KubectlBin:        "kubectl",
		DebugImage:        DefaultDebugImage,
		ProtectedContexts: fileCfg.ProtectedContexts,
		Quiet:             fileCfg.Quiet,
		DiscoveryTTL:      DefaultDiscoveryTTL,
		ObjectCacheTTL:    DefaultObjectCacheTTL,
		CacheDir:          resolveCacheDir(getenv),
	}

	if fileCfg.KubectlBin != "" {
		rt.KubectlBin = fileCfg.KubectlBin
	}
	if fileCfg.DebugImage != "" {
		rt.DebugImage = fileCfg.DebugImage
	}
	if fileCfg.DebugNamespace != "" {
		rt.DebugNamespace = fileCfg.DebugNamespace
	}
	if fileCfg.DiscoveryTTL != "" {
		d, err := time.ParseDuration(fileCfg.DiscoveryTTL)
		if err != nil {
			return Runtime{}, fmt.Errorf("invalid config discoveryTTL %q: %w", fileCfg.DiscoveryTTL, err)
		}
		rt.DiscoveryTTL = d
	}
	if fileCfg.ObjectCacheTTL != "" {
		d, err := time.ParseDuration(fileCfg.ObjectCacheTTL)
		if err != nil {
			return Runtime{}, fmt.Errorf("invalid config objectCacheTTL %q: %w", fileCfg.ObjectCacheTTL, err)
		}
		rt.ObjectCacheTTL = d
	}

	// Environment overrides.
	if v := strings.TrimSpace(getenv("KF_KUBECTL")); v != "" {
		rt.KubectlBin = v
	}
	if v := strings.TrimSpace(getenv("KF_IMAGE")); v != "" {
		rt.DebugImage = v
	}
	if isTruthyEnv(getenv("KF_QUIET")) {
		rt.Quiet = true
	}

	// Flag overrides (highest priority).
	if opts.Flags.KubectlBin != "" {
		rt.KubectlBin = opts.Flags.KubectlBin
	}
	if opts.Flags.Image != "" {
		rt.DebugImage = opts.Flags.Image
	}
	if opts.Flags.DebugNS != "" {
		rt.DebugNamespace = opts.Flags.DebugNS
	}
	if opts.Flags.Quiet {
		rt.Quiet = true
	}

	// Load kubeconfig metadata.
	rt.KubeconfigPath = firstNonEmpty(opts.Flags.Kubeconfig, getenv("KUBECONFIG"))
	rt.Context = opts.Flags.Context
	rt.KubeconfigNamespace = "default"

	loadingRules := clientcmd.NewDefaultClientConfigLoadingRules()
	if rt.KubeconfigPath != "" {
		loadingRules.Precedence = filepath.SplitList(rt.KubeconfigPath)
	}
	overrides := &clientcmd.ConfigOverrides{}
	if opts.Flags.Context != "" {
		overrides.CurrentContext = opts.Flags.Context
	}
	cc := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loadingRules, overrides)

	if rawCfg, err := cc.RawConfig(); err == nil {
		if rt.Context == "" {
			rt.Context = rawCfg.CurrentContext
		}
		if ctxObj, ok := rawCfg.Contexts[rt.Context]; ok && ctxObj != nil {
			if ctxObj.Namespace != "" {
				rt.KubeconfigNamespace = ctxObj.Namespace
			}
			if clusterObj, ok := rawCfg.Clusters[ctxObj.Cluster]; ok && clusterObj != nil {
				rt.APIServer = clusterObj.Server
			}
		}
	} else if !opts.Flags.PrintOnly && opts.Flags.Kubeconfig != "" {
		return Runtime{}, fmt.Errorf("load kubeconfig %q: %w", opts.Flags.Kubeconfig, err)
	}

	// Namespace resolution chain:
	// -n/--namespace > KF_NS (warn on mismatch with kubeconfig) > kubeconfig ns > "default".
	rt.AllNamespaces = opts.Flags.AllNamespaces
	envNS := strings.TrimSpace(getenv("KF_NS"))

	switch {
	case opts.Flags.Namespace != "":
		rt.Namespace = opts.Flags.Namespace
	case envNS != "":
		rt.Namespace = envNS
		if !opts.Flags.AllNamespaces && envNS != rt.KubeconfigNamespace {
			rt.Warnings = append(rt.Warnings,
				fmt.Sprintf("⚠ KF_NS=%s overrides kubeconfig ns=%s (context=%s)", envNS, rt.KubeconfigNamespace, nonEmptyOr(rt.Context, "<none>")))
		}
	default:
		rt.Namespace = rt.KubeconfigNamespace
	}

	return rt, nil
}

// LoadFileConfig reads an optional YAML config file. Missing files return an empty config.
func LoadFileConfig(p string) (FileConfig, error) {
	if strings.TrimSpace(p) == "" {
		return FileConfig{}, nil
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return FileConfig{}, nil
		}
		return FileConfig{}, fmt.Errorf("read config %q: %w", p, err)
	}
	var cfg FileConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return FileConfig{}, fmt.Errorf("parse config %q: %w", p, err)
	}
	return cfg, nil
}

// IsProtectedContext reports whether ctx matches any glob pattern in patterns.
func IsProtectedContext(ctx string, patterns []string) bool {
	if ctx == "" || len(patterns) == 0 {
		return false
	}
	lowerCtx := strings.ToLower(ctx)
	for _, pat := range patterns {
		pat = strings.ToLower(strings.TrimSpace(pat))
		if pat == "" {
			continue
		}
		if matched, err := path.Match(pat, lowerCtx); err == nil && matched {
			return true
		}
	}
	return false
}

func resolveConfigPath(getenv func(string) string) string {
	if xdg := strings.TrimSpace(getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "kf", "config.yaml")
	}
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "kf", "config.yaml")
	}
	return ""
}

func resolveCacheDir(getenv func(string) string) string {
	if xdg := strings.TrimSpace(getenv("XDG_CACHE_HOME")); xdg != "" {
		return filepath.Join(xdg, "kf")
	}
	if dir, err := os.UserCacheDir(); err == nil && dir != "" {
		return filepath.Join(dir, "kf")
	}
	return filepath.Join(os.TempDir(), "kf-cache")
}

func isTruthyEnv(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func nonEmptyOr(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}
