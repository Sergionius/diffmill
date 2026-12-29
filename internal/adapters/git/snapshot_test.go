package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/engine"
)

func TestSnapshotDoesNotModifyRealIndex(t *testing.T) {
	dir := gitTestRepo(t)
	ws := Workspace{}
	base, err := ws.Baseline(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	indexBefore := base.Index
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ws.Snapshot(context.Background(), dir, base); err != nil {
		t.Fatal(err)
	}
	indexAfter, _, err := command(context.Background(), dir, nil, "write-tree")
	if err != nil {
		t.Fatal(err)
	}
	if indexBefore != strings.TrimSpace(indexAfter) {
		t.Fatalf("real index changed: before=%q after=%q", indexBefore, indexAfter)
	}
}

func TestSnapshotValuesAreComparable(t *testing.T) {
	base := engine.Baseline{Head: "head", Branch: "main", Index: "tree"}
	if base != (engine.Baseline{Head: "head", Branch: "main", Index: "tree"}) {
		t.Fatal("baseline should be a comparable value")
	}
	if (engine.Snapshot{ID: "tree"}) != (engine.Snapshot{ID: "tree"}) {
		t.Fatal("snapshot should be a comparable value")
	}
}
