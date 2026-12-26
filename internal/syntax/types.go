// Package syntax parses kf's postfix action grammar without external I/O or kubectl dependencies.
package syntax

// Kind identifies the top-level command category.
type Kind string

const (
	KindHelp       Kind = "help"
	KindVersion    Kind = "version"
	KindResource   Kind = "resource"
	KindApply      Kind = "apply"
	KindExec       Kind = "exec"
	KindNodeDebug  Kind = "node-debug"
	KindClean      Kind = "clean"
	KindCache      Kind = "cache"
	KindCompletion Kind = "completion"
)

// Action identifies the canonical postfix resource action.
type Action string

const (
	ActionList     Action = "list"
	ActionWide     Action = "wide"
	ActionWatch    Action = "watch"
	ActionDescribe Action = "describe"
	ActionYAML     Action = "yaml"
	ActionJSON     Action = "json"
	ActionLogs     Action = "logs"
	ActionTail     Action = "tail"
	ActionTailf    Action = "tailf"
	ActionExec     Action = "exec"
	ActionEdit     Action = "edit"
	ActionRestart  Action = "restart"
	ActionDelete   Action = "delete"
	ActionForceDel Action = "rm"
	ActionLike     Action = "like"
)

// Flags holds global CLI flags accepted before or after positional arguments (prior to "--").
type Flags struct {
	Namespace          string
	Context            string
	AllNamespaces      bool
	ShowCmd            bool
	PrintOnly          bool
	Quiet              bool
	Plain              bool
	Exact              bool
	KubectlBin         string
	Kubeconfig         string
	Yes                bool
	ConfirmTarget      string
	DebugNS            string
	LegacyNsenter      bool
	Image              string
	IncludeTerminating bool
	AllowNodeDelete    bool
}

// LogsSpec holds parsed arguments for logs / tail / tailf actions.
type LogsSpec struct {
	Previous      bool
	Follow        bool
	HasTail       bool
	TailLines     int
	Container     string
	AllContainers bool
	Timestamps    bool
	Prefix        bool
	Since         string
	ExtraFlags    []string
}

// ParsedCommand represents a validated, normalized kf invocation.
type ParsedCommand struct {
	Kind           Kind
	Flags          Flags
	Resource       string
	Target         string
	TargetExact    bool
	Action         Action
	ActionArgs     []string
	Logs           *LogsSpec
	Container      string
	SubAction      string
	RawKubectlArgs []string
}

// ResourceInfo describes a Kubernetes API resource used for scoping and completion.
type ResourceInfo struct {
	Group        string   `json:"group"`
	Version      string   `json:"version"`
	Name         string   `json:"name"`
	SingularName string   `json:"singularName,omitempty"`
	Kind         string   `json:"kind,omitempty"`
	ShortNames   []string `json:"shortNames,omitempty"`
	Namespaced   bool     `json:"namespaced"`
	Verbs        []string `json:"verbs,omitempty"`
}

// QualifiedName returns "<name>.<group>" for non-core resources and "<name>" for core resources.
func (r ResourceInfo) QualifiedName() string {
	if r.Group == "" {
		return r.Name
	}
	return r.Name + "." + r.Group
}

// IsDestructive reports whether an action mutates or deletes cluster resources.
func (a Action) IsDestructive() bool {
	switch a {
	case ActionDelete, ActionForceDel, ActionRestart, ActionEdit:
		return true
	default:
		return false
	}
}

// IsReadOnly reports whether an action only reads cluster state.
func (a Action) IsReadOnly() bool {
	switch a {
	case ActionList, ActionWide, ActionWatch, ActionDescribe, ActionYAML, ActionJSON, ActionLogs, ActionTail, ActionTailf, ActionLike:
		return true
	default:
		return false
	}
}
