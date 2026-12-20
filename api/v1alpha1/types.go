// Package v1alpha1 holds the ConfigUpdater resource types. The json tags
// match the proposal's API section, so the controller can add kubebuilder
// markers later without renaming fields.
package v1alpha1

// APIVersion and Kind identify a ConfigUpdater.
const (
	APIVersion = "configupdater.ngdmquannn.github.io/v1alpha1"
	Kind       = "ConfigUpdater"
)

// Values of Render.As.
const (
	RenderArgs = "Args"
	RenderEnv  = "Env"
)

// Values of Workload.SchemaCheck.
const (
	SchemaEnforce = "Enforce"
	SchemaWarn    = "Warn"
	SchemaOff     = "Off"
)

// DefaultArgTemplate renders a flag as --name=value.
var DefaultArgTemplate = []string{"--{name}={value}"}

// ConfigUpdater connects one AppConfig source to one GitOps branch.
type ConfigUpdater struct {
	APIVersion string     `json:"apiVersion"`
	Kind       string     `json:"kind"`
	Metadata   ObjectMeta `json:"metadata"`
	Spec       Spec       `json:"spec"`
}

// ObjectMeta is the part of Kubernetes object metadata the CLI needs.
type ObjectMeta struct {
	Name        string            `json:"name"`
	Namespace   string            `json:"namespace,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
}

// Spec is the desired state of a ConfigUpdater.
type Spec struct {
	Source      Source    `json:"source"`
	Environment string    `json:"environment"`
	WriteBack   WriteBack `json:"writeBack"`
	Policy      Policy    `json:"policy,omitempty"`
	Targets     []Target  `json:"targets"`
	Interval    string    `json:"interval,omitempty"`
	Suspend     bool      `json:"suspend,omitempty"`
	// Alerts renders developer alert rules; nil leaves alerts alone.
	Alerts *Alerts `json:"alerts,omitempty"`
}

// Source is the OCI repository that holds AppConfig artifacts.
type Source struct {
	Repository  string       `json:"repository"`
	TagPattern  string       `json:"tagPattern"`
	Credentials *Credentials `json:"credentials,omitempty"`
}

// WriteBack is the GitOps repository and branch to write to.
type WriteBack struct {
	Repository  string       `json:"repository"`
	Branch      string       `json:"branch"`
	Mode        string       `json:"mode"`
	PullRequest *PullRequest `json:"pullRequest,omitempty"`
	Credentials Credentials  `json:"credentials"`
}

// PullRequest configures merge requests in PullRequest mode.
type PullRequest struct {
	Provider string   `json:"provider"`
	Labels   []string `json:"labels,omitempty"`
}

// Credentials points to a Secret in the controller namespace.
type Credentials struct {
	SecretRef SecretRef `json:"secretRef"`
}

// SecretRef names a Secret.
type SecretRef struct {
	Name string `json:"name"`
}

// Policy lists the names an AppConfig may set, as globs.
type Policy struct {
	AllowFlags       []string `json:"allowFlags,omitempty"`
	DenyFlags        []string `json:"denyFlags,omitempty"`
	AllowEnv         []string `json:"allowEnv,omitempty"`
	DenyEnv          []string `json:"denyEnv,omitempty"`
	AllowPassthrough []string `json:"allowPassthrough,omitempty"`
}

// Target is a glob of directories in the GitOps repository and the
// workloads to configure in each.
type Target struct {
	Path      string     `json:"path"`
	Workloads []Workload `json:"workloads"`
}

// Workload selects one container in one or more workloads of a target.
type Workload struct {
	Kind         string `json:"kind"`
	Name         string `json:"name,omitempty"`
	NameSelector string `json:"nameSelector,omitempty"`
	Container    string `json:"container"`
	Render       Render `json:"render,omitempty"`
	SchemaCheck  string `json:"schemaCheck,omitempty"`
}

// Render says how flags reach the container.
type Render struct {
	As          string   `json:"as,omitempty"`
	ArgTemplate []string `json:"argTemplate,omitempty"`
}
