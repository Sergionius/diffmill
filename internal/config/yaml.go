package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"gopkg.in/yaml.v3"
)

var errTooLarge = errors.New("configuration exceeds the size limit")

// DecodeGlobal decodes one strict global configuration document.
func DecodeGlobal(data []byte) (GlobalConfig, error) {
	var out GlobalConfig
	if err := decode(data, "global", func(root *yaml.Node) error { return validateGlobal(root) }, &out); err != nil {
		return GlobalConfig{}, diagnostic{err}
	}
	return out, nil
}

// DecodeProject decodes one strict project configuration document.
func DecodeProject(data []byte) (ProjectConfig, error) {
	var out ProjectConfig
	if err := decode(data, "project", func(root *yaml.Node) error { return validateProject(root) }, &out); err != nil {
		return ProjectConfig{}, diagnostic{err}
	}
	return out, nil
}

// ParseGlobal and ParseProject are aliases useful to callers that treat YAML
// parsing as a format operation rather than a decode operation.
func ParseGlobal(data []byte) (GlobalConfig, error)   { return DecodeGlobal(data) }
func ParseProject(data []byte) (ProjectConfig, error) { return DecodeProject(data) }

func ValidateGlobal(data []byte) error {
	_, err := DecodeGlobal(data)
	return err
}

func ValidateProject(data []byte) error {
	_, err := DecodeProject(data)
	return err
}

func DecodeGlobalReader(r io.Reader) (GlobalConfig, error) {
	data, err := readSnapshot(r)
	if err != nil {
		return GlobalConfig{}, err
	}
	return DecodeGlobal(data)
}

func DecodeProjectReader(r io.Reader) (ProjectConfig, error) {
	data, err := readSnapshot(r)
	if err != nil {
		return ProjectConfig{}, err
	}
	return DecodeProject(data)
}

func readSnapshot(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read configuration: %w", err)
	}
	return data, nil
}

func decode(data []byte, kind string, validate func(*yaml.Node) error, out any) error {
	if int64(len(data)) > MaxBytes {
		return fmt.Errorf("invalid %s configuration: %w", kind, errTooLarge)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var document yaml.Node
	if err := decoder.Decode(&document); err != nil {
		return fmt.Errorf("invalid %s configuration: malformed YAML", kind)
	}
	if document.Kind == 0 {
		return fmt.Errorf("invalid %s configuration: document is empty", kind)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("invalid %s configuration: exactly one document is required", kind)
	}
	if err := validate(&document); err != nil {
		return fmt.Errorf("invalid %s configuration: %w", kind, err)
	}
	// The node has already undergone type and schema validation. Decode it
	// only after that validation, so YAML's convenience conversions cannot
	// turn a malformed value into an executable setting.
	if err := document.Decode(out); err != nil {
		return fmt.Errorf("invalid %s configuration: malformed document", kind)
	}
	return nil
}
