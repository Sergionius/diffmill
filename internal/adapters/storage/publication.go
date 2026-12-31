package storage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/Sergionius/diffmill/internal/engine"
)

// Each marker is immutable. A crash leaves the last known phase visible;
// neither status nor resume may repeat an uncertain Git operation.
func (s *SQLiteStore) RecordPublication(id engine.RunID, p engine.Publication) error {
	if !validRunID(id) {
		return fmt.Errorf("invalid run ID")
	}
	name := "publication.json"
	switch p.Status {
	case "committing", "pushing":
		name = p.Status + ".json"
	}
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return writeImmutable(filepath.Join(s.layout.Runs, string(id), name), data)
}

var commitID = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

func (s *SQLiteStore) publication(id engine.RunID) engine.Publication {
	dir := filepath.Join(s.layout.Runs, string(id))
	unknown := engine.Publication{Status: "publication_unknown"}
	for _, name := range []string{"publication.json", "pushing.json", "committing.json"} {
		path := filepath.Join(dir, name)
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			continue
		}
		data, err := readPrivate(path)
		var p engine.Publication
		if err != nil || json.Unmarshal(data, &p) != nil {
			return unknown
		}
		switch p.Status {
		case "committing", "commit_failed":
			if p.Commit != "" {
				return unknown
			}
		case "committed", "pushing", "pushed", "push_failed":
			if !commitID.MatchString(p.Commit) {
				return unknown
			}
		default:
			return unknown
		}
		return p
	}
	return engine.Publication{}
}
