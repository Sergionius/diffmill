package config

import (
	_ "embed"
	"io"
)

//go:embed project.schema.json
var projectSchema []byte

func ProjectSchema() []byte                { return append([]byte(nil), projectSchema...) }
func WriteProjectSchema(w io.Writer) error { _, err := w.Write(projectSchema); return err }
