package main

import (
	"errors"

	"github.com/Sergionius/diffmill/internal/config"
)

func loadGlobalConfiguration(userDir, root string) (*config.GlobalConfig, error) {
	paths, err := config.NewPaths(userDir, root)
	if err != nil {
		return nil, err
	}
	snap, err := config.ReadSnapshot(paths.GlobalFile())
	if errors.Is(err, config.ErrConfigNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	doc, err := config.DecodeGlobal(snap.Bytes)
	if err != nil {
		return nil, err
	}
	return &doc, nil
}

type projectConfiguration struct {
	Snapshot config.Snapshot
	Document config.ProjectConfig
}

// loadProjectConfiguration reads and decodes the same immutable bytes used for
// the resume hash. A missing project file is a supported state; other file
// errors are returned to the caller.
func loadProjectConfiguration(userConfigDir, root string) (*projectConfiguration, error) {
	paths, err := config.NewPaths(userConfigDir, root)
	if err != nil {
		return nil, err
	}
	snapshot, err := config.ReadSnapshot(paths.ProjectFile())
	if err != nil {
		if errors.Is(err, config.ErrConfigNotFound) {
			return nil, nil
		}
		return nil, err
	}
	document, err := config.DecodeProject(snapshot.Bytes)
	if err != nil {
		return nil, err
	}
	return &projectConfiguration{Snapshot: snapshot, Document: document}, nil
}
