package config

import (
	"encoding/json"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"gopkg.in/yaml.v3"
)

func TestProjectSchemaIsValidJSONAndAllowsInheritedRoles(t *testing.T) {
	var schema map[string]any
	if err := json.Unmarshal(ProjectSchema(), &schema); err != nil {
		t.Fatal(err)
	}
	if schema["$schema"] != "https://json-schema.org/draft/2020-12/schema" {
		t.Fatalf("schema=%v", schema["$schema"])
	}
	project := []byte(`version: 1
agents:
  planner: {model: test/planner, effort: high}
workflows:
  feature:
    steps:
      - agent: planner
      - agent: developer
      - run: [go, test, ./...]
      - agent: reviewer
`)
	if _, err := DecodeProject(project); err != nil {
		t.Fatalf("inherited project rejected: %v", err)
	}
	compiled := compileProjectSchema(t)
	assertSchemaAccepts(t, compiled, project)
}

func compileProjectSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	compiler := jsonschema.NewCompiler()
	var document map[string]any
	if err := json.Unmarshal(ProjectSchema(), &document); err != nil {
		t.Fatal(err)
	}
	// The validator supplies the Draft 2020-12 dialect; remove only the
	// external meta-schema URL so this test remains hermetic.
	delete(document, "$schema")
	delete(document, "$id")
	resource := "project.json"
	if err := compiler.AddResource(resource, document); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile(resource)
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func assertSchemaAccepts(t *testing.T, schema *jsonschema.Schema, yamlData []byte) {
	t.Helper()
	var value any
	if err := yaml.Unmarshal(yamlData, &value); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var jsonValue any
	if err := json.Unmarshal(data, &jsonValue); err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(jsonValue); err != nil {
		t.Fatalf("schema rejected valid YAML: %v", err)
	}
}

func TestProjectValidationRejectsEffortForExplicitNonPi(t *testing.T) {
	project := []byte(`version: 1
agents:
  planner: {engine: pi, model: test/planner}
  developer: {engine: pi, model: test/developer}
  reviewer: {engine: claude, model: test/reviewer, effort: high}
workflows:
  feature:
    steps: [{agent: planner}, {agent: developer}, {agent: reviewer}]
`)
	p, err := DecodeProject(project)
	if err != nil {
		t.Fatal(err)
	}
	compiled := compileProjectSchema(t)
	var value any
	if err := yaml.Unmarshal(project, &value); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(value)
	var jsonValue any
	if err := json.Unmarshal(data, &jsonValue); err != nil {
		t.Fatal(err)
	}
	if err := compiled.Validate(jsonValue); err == nil {
		t.Fatal("schema accepted explicit non-Pi effort")
	}
	if _, err := Resolve(ResolveInput{Project: &p}); err == nil {
		t.Fatal("resolved non-Pi effort")
	}
}
