package config

import (
	"fmt"
	"time"

	"github.com/Sergionius/diffmill/internal/domain"
	"gopkg.in/yaml.v3"
)

var roleNames = []string{"planner", "developer", "reviewer"}

func validateGlobal(root *yaml.Node) error {
	m, err := documentMap(root, "document")
	if err != nil {
		return err
	}
	if err := requireVersion(m, "document"); err != nil {
		return err
	}
	if err := onlyKeys(m, "document", "version", "agents", "allow_auto_push"); err != nil {
		return err
	}
	if n := field(m, "allow_auto_push"); n != nil && (n.Kind != yaml.ScalarNode || n.Tag != "!!bool") {
		return invalid("allow_auto_push", "boolean required")
	}
	if n := field(m, "agents"); n != nil {
		if err := validateAgents(n, "agents"); err != nil {
			return err
		}
	}
	return nil
}

func validateProject(root *yaml.Node) error {
	m, err := documentMap(root, "document")
	if err != nil {
		return err
	}
	if err := requireVersion(m, "document"); err != nil {
		return err
	}
	if err := onlyKeys(m, "document", "version", "agents", "workflows"); err != nil {
		return err
	}
	agents := field(m, "agents")
	if agents != nil {
		if err := validateAgents(agents, "agents"); err != nil {
			return err
		}
	}
	workflows := field(m, "workflows")
	if workflows == nil {
		return missing("workflows")
	}
	wm, err := mapping(workflows, "workflows")
	if err != nil {
		return err
	}
	if err := onlyKeys(wm, "workflows", "feature"); err != nil {
		return err
	}
	feature := field(wm, "feature")
	if feature == nil {
		return missing("workflows.feature")
	}
	return validateFeature(feature, "workflows.feature")
}

func validateAgents(node *yaml.Node, path string) error {
	m, err := mapping(node, path)
	if err != nil {
		return err
	}
	if err := onlyKeys(m, path, roleNames...); err != nil {
		return err
	}
	for _, role := range roleNames {
		a := field(m, role)
		if a == nil {
			continue
		}
		if err := validateAgent(a, path+"."+role); err != nil {
			return err
		}
	}
	return nil
}

func validateAgent(node *yaml.Node, path string) error {
	m, err := mapping(node, path)
	if err != nil {
		return err
	}
	if err := onlyKeys(m, path, "engine", "model", "effort"); err != nil {
		return err
	}
	engine := field(m, "engine")
	model := field(m, "model")
	effort := field(m, "effort")
	if engine != nil {
		if err := stringNode(engine, path+".engine"); err != nil {
			return err
		}
	}
	if engine != nil && engine.Value == "" {
		return invalid(path+".engine", "empty string")
	}
	if model != nil {
		if err := stringNode(model, path+".model"); err != nil {
			return err
		}
		if model.Value == "" {
			return invalid(path+".model", "empty string")
		}
	}
	if effort != nil {
		if err := stringNode(effort, path+".effort"); err != nil {
			return err
		}
		if effort.Value == "" {
			return invalid(path+".effort", "empty string")
		}
		if err := domain.ValidateEffort(effort.Value); err != nil {
			return invalid(path+".effort", err.Error())
		}
	}
	return nil
}

func validateFeature(node *yaml.Node, path string) error {
	m, err := mapping(node, path)
	if err != nil {
		return err
	}
	if err := onlyKeys(m, path, "steps", "max_fixes", "step_timeout", "auto_save_plan", "auto_commit", "auto_push"); err != nil {
		return err
	}
	steps := field(m, "steps")
	if steps == nil {
		return missing(path + ".steps")
	}
	if steps.Kind != yaml.SequenceNode || steps.Tag != "!!seq" || len(steps.Content) == 0 {
		return invalid(path+".steps", "non-empty sequence required")
	}
	roles := make([]string, 0, 3)
	for i, step := range steps.Content {
		p := fmt.Sprintf("%s.steps[%d]", path, i)
		sm, err := mapping(step, p)
		if err != nil {
			return err
		}
		if err := onlyKeys(sm, p, "agent", "run", "processor"); err != nil {
			return err
		}
		agent, run, processor := field(sm, "agent"), field(sm, "run"), field(sm, "processor")
		if (agent == nil) == (run == nil) {
			if processor != nil {
				return invalid(p+".processor", "only allowed with run")
			}
			return invalid(p, "exactly one of agent or run is required")
		}
		if agent != nil {
			if err := stringNode(agent, p+".agent"); err != nil {
				return err
			}
			if agent.Value != "planner" && agent.Value != "developer" && agent.Value != "reviewer" {
				return invalid(p+".agent", "unsupported role")
			}
			roles = append(roles, agent.Value)
		} else {
			if err := validateRun(run, p+".run"); err != nil {
				return err
			}
			if processor != nil {
				if err := validateRun(processor, p+".processor"); err != nil {
					return err
				}
			}
		}
	}
	if len(roles) != 3 || roles[0] != "planner" || roles[1] != "developer" || roles[2] != "reviewer" ||
		steps.Content[0].Kind != yaml.MappingNode || field(steps.Content[0], "agent") == nil ||
		steps.Content[1].Kind != yaml.MappingNode || field(steps.Content[1], "agent") == nil ||
		steps.Content[len(steps.Content)-1].Kind != yaml.MappingNode || field(steps.Content[len(steps.Content)-1], "agent") == nil {
		return invalid(path+".steps", "expected planner, developer, checks, reviewer in order")
	}
	for i := 2; i < len(steps.Content)-1; i++ {
		if steps.Content[i].Kind != yaml.MappingNode || field(steps.Content[i], "run") == nil {
			return invalid(path+".steps", "checks are only allowed between developer and reviewer")
		}
	}
	for _, key := range []string{"auto_save_plan", "auto_commit", "auto_push"} {
		if n := field(m, key); n != nil && (n.Kind != yaml.ScalarNode || n.Tag != "!!bool") {
			return invalid(path+"."+key, "boolean required")
		}
	}
	enabled := func(key string) bool {
		var value bool
		n := field(m, key)
		return n != nil && n.Decode(&value) == nil && value
	}
	if enabled("auto_push") && !enabled("auto_commit") {
		return invalid(path+".auto_push", "requires auto_commit: true")
	}
	max := field(m, "max_fixes")
	if max != nil {
		if max.Kind != yaml.ScalarNode || max.Tag != "!!int" {
			return invalid(path+".max_fixes", "non-negative integer required")
		}
		var value int
		if err := max.Decode(&value); err != nil || value < 0 {
			return invalid(path+".max_fixes", "non-negative integer required")
		}
	}
	timeout := field(m, "step_timeout")
	if timeout != nil {
		if err := stringNode(timeout, path+".step_timeout"); err != nil {
			return err
		}
		d, err := time.ParseDuration(timeout.Value)
		if err != nil || d <= 0 {
			return invalid(path+".step_timeout", "positive Go duration required")
		}
	}
	return nil
}

func validateRun(node *yaml.Node, path string) error {
	if node.Kind != yaml.SequenceNode || node.Tag != "!!seq" || len(node.Content) == 0 {
		return invalid(path, "non-empty argv sequence required")
	}
	for i, arg := range node.Content {
		if err := stringNode(arg, fmt.Sprintf("%s[%d]", path, i)); err != nil {
			return err
		}
		if i == 0 && arg.Value == "" {
			return invalid(path+"[0]", "executable must not be empty")
		}
	}
	return nil
}

func documentMap(root *yaml.Node, path string) (*yaml.Node, error) {
	if root.Kind != yaml.DocumentNode || len(root.Content) != 1 {
		return nil, invalid(path, "one YAML document required")
	}
	if err := scanNodes(root.Content[0]); err != nil {
		return nil, err
	}
	return mapping(root.Content[0], path)
}

func scanNodes(node *yaml.Node) error {
	if node.Anchor != "" || node.Kind == yaml.AliasNode {
		return invalid("document", "anchors and aliases are not supported")
	}
	if node.Style&yaml.TaggedStyle != 0 {
		return invalid("document", "explicit tags are not supported")
	}
	if node.Kind == yaml.MappingNode {
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i]
			if key.Kind != yaml.ScalarNode || key.Tag != "!!str" {
				return invalid("document", "mapping keys must be strings")
			}
			if key.Value == "<<" {
				return invalid("document", "merge keys are not supported")
			}
			if err := scanNodes(node.Content[i]); err != nil {
				return err
			}
			if err := scanNodes(node.Content[i+1]); err != nil {
				return err
			}
		}
	} else {
		for _, child := range node.Content {
			if err := scanNodes(child); err != nil {
				return err
			}
		}
	}
	return nil
}

func mapping(node *yaml.Node, path string) (*yaml.Node, error) {
	if node.Kind != yaml.MappingNode || node.Tag != "!!map" {
		return nil, invalid(path, "mapping required")
	}
	return node, nil
}

func field(m *yaml.Node, name string) *yaml.Node {
	for i := 0; i < len(m.Content); i += 2 {
		if m.Content[i].Value == name {
			return m.Content[i+1]
		}
	}
	return nil
}

func onlyKeys(m *yaml.Node, path string, allowed ...string) error {
	set := make(map[string]struct{}, len(allowed))
	for _, key := range allowed {
		set[key] = struct{}{}
	}
	seen := make(map[string]struct{}, len(m.Content)/2)
	for i := 0; i < len(m.Content); i += 2 {
		key := m.Content[i].Value
		if _, ok := set[key]; !ok {
			return invalid(path, "unknown field")
		}
		if _, ok := seen[key]; ok {
			return invalid(path, "duplicate field")
		}
		seen[key] = struct{}{}
	}
	return nil
}

func requireVersion(m *yaml.Node, path string) error {
	n := field(m, "version")
	if n == nil {
		return missing(path + ".version")
	}
	if n.Kind != yaml.ScalarNode || n.Tag != "!!int" || n.Value != "1" {
		return invalid(path+".version", "version 1 required")
	}
	return nil
}

func stringNode(node *yaml.Node, path string) error {
	if node.Kind != yaml.ScalarNode || node.Tag != "!!str" {
		return invalid(path, "string required")
	}
	return nil
}

func missing(path string) error         { return fmt.Errorf("missing field at %s", path) }
func invalid(path, reason string) error { return fmt.Errorf("invalid field at %s: %s", path, reason) }
