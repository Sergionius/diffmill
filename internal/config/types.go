package config

import "time"

// Version is the only configuration document version understood by M4.
const Version = 1

// MaxBytes bounds a configuration snapshot before it is parsed.
const MaxBytes int64 = 1 << 20

// MaxConfigBytes is the public name for the snapshot limit.
const MaxConfigBytes = MaxBytes

type Role string

const (
	Planner   Role = "planner"
	Developer Role = "developer"
	Reviewer  Role = "reviewer"
)

// AgentConfig describes one role. Model is a pointer so omission is distinct
// from an explicitly supplied (and invalid) empty model.
type AgentConfig struct {
	Engine string  `yaml:"engine"`
	Model  *string `yaml:"model,omitempty"`
	Effort *string `yaml:"effort,omitempty"`
}

type AgentsConfig struct {
	Planner   AgentConfig `yaml:"planner"`
	Developer AgentConfig `yaml:"developer"`
	Reviewer  AgentConfig `yaml:"reviewer"`
}

type GlobalConfig struct {
	AllowAutoPush bool         `yaml:"allow_auto_push,omitempty"`
	Version       int          `yaml:"version"`
	Agents        AgentsConfig `yaml:"agents,omitempty"`
}

type Step struct {
	Agent     string   `yaml:"agent,omitempty"`
	Run       []string `yaml:"run,omitempty"`
	Processor []string `yaml:"processor,omitempty"`
}

type FeatureConfig struct {
	AutoCommit   bool    `yaml:"auto_commit,omitempty"`
	AutoPush     bool    `yaml:"auto_push,omitempty"`
	AutoSavePlan bool    `yaml:"auto_save_plan,omitempty"`
	Steps        []Step  `yaml:"steps"`
	MaxFixes     *int    `yaml:"max_fixes,omitempty"`
	StepTimeout  *string `yaml:"step_timeout,omitempty"`
}

type WorkflowsConfig struct {
	Feature FeatureConfig `yaml:"feature"`
}

type ProjectConfig struct {
	Version   int             `yaml:"version"`
	Agents    AgentsConfig    `yaml:"agents"`
	Workflows WorkflowsConfig `yaml:"workflows"`
}

// Document aliases make the distinction between the two YAML documents
// explicit for callers without introducing another representation.
type GlobalDocument = GlobalConfig
type ProjectDocument = ProjectConfig
type RoleConfig = AgentConfig
type FeatureWorkflow = FeatureConfig
type WorkflowStep = Step

// EffectiveMaxFixes returns the project default when max_fixes was omitted.
func (f FeatureConfig) EffectiveMaxFixes() int {
	if f.MaxFixes == nil {
		return 2
	}
	return *f.MaxFixes
}

// EffectiveStepTimeout returns the project default when step_timeout was omitted.
func (f FeatureConfig) EffectiveStepTimeout() time.Duration {
	if f.StepTimeout == nil {
		return 15 * time.Minute
	}
	d, _ := time.ParseDuration(*f.StepTimeout)
	return d
}

func (a AgentsConfig) Get(role Role) AgentConfig {
	switch role {
	case Planner:
		return a.Planner
	case Developer:
		return a.Developer
	case Reviewer:
		return a.Reviewer
	default:
		return AgentConfig{}
	}
}
