package git

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/engine"
)

func TestSnapshotDoesNotModifyRealIndex(t *testing.T) {
	ctx := context.Background()
	dir := gitTestRepo(t)
	ws := Workspace{}
	base, err := ws.Baseline(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	indexBefore := base.Index
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	snapshot, err := ws.Snapshot(ctx, dir, base)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ws.Diff(ctx, dir, base, snapshot); err != nil {
		t.Fatal(err)
	}
	indexAfter, _, err := command(ctx, dir, nil, "write-tree")
	if err != nil {
		t.Fatal(err)
	}
	if indexBefore != strings.TrimSpace(indexAfter) {
		t.Fatalf("real index changed: before=%q after=%q", indexBefore, indexAfter)
	}
	// No temporary index file or leftover lock file may survive the
	// snapshot and diff operations.
	leftovers, err := filepath.Glob(filepath.Join(dir, ".git", "diffmill-index-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(leftovers) != 0 {
		t.Fatalf("temporary index files left behind: %v", leftovers)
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

func TestSnapshotDiffDescribesOnlyCapturedState(t *testing.T) {
	ctx := context.Background()
	ws := Workspace{}
	dir := gitTestRepo(t)
	base, err := ws.Baseline(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	// State A: greeting.txt modified once.
	if err := os.WriteFile(filepath.Join(dir, "greeting.txt"), []byte("A\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	snapshotA, err := ws.Snapshot(ctx, dir, base)
	if err != nil {
		t.Fatal(err)
	}
	// State B: the same file changes again after the snapshot was captured.
	if err := os.WriteFile(filepath.Join(dir, "greeting.txt"), []byte("B\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	comparison, err := ws.Diff(ctx, dir, base, snapshotA)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(comparison.Diff, "A") || strings.Contains(comparison.Diff, "B") {
		t.Fatalf("snapshot diff leaked later working copy state: %q", comparison.Diff)
	}
	if !reflect.DeepEqual(comparison.ChangedPaths, []string{"greeting.txt"}) {
		t.Fatalf("changed paths=%v", comparison.ChangedPaths)
	}
	snapshotB, err := ws.Snapshot(ctx, dir, base)
	if err != nil {
		t.Fatal(err)
	}
	if snapshotB.ID == snapshotA.ID {
		t.Fatal("state B produced the same snapshot identifier as state A")
	}
	bComparison, err := ws.Diff(ctx, dir, base, snapshotB)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(bComparison.Diff, "B") || strings.Contains(bComparison.Diff, "A") {
		t.Fatalf("snapshot B diff is not self-consistent: %q", bComparison.Diff)
	}
}

// Two captures of an unchanged working copy record the same immutable
// snapshot identifier and an empty comparison. This is the low-level
// property the engine relies on to reject a fix that made no progress
// against the previous attempt.
func TestSnapshotIDsEqualWhileWorkingCopyUnchanged(t *testing.T) {
	ctx := context.Background()
	ws := Workspace{}
	dir := gitTestRepo(t)
	base, err := ws.Baseline(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	first, err := ws.Snapshot(ctx, dir, base)
	if err != nil {
		t.Fatal(err)
	}
	second, err := ws.Snapshot(ctx, dir, base)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != base.Index || second.ID != base.Index {
		t.Fatalf("unchanged working copy produced moving identifiers: base=%q first=%q second=%q", base.Index, first.ID, second.ID)
	}
	comparison, err := ws.Diff(ctx, dir, base, first)
	if err != nil {
		t.Fatal(err)
	}
	if comparison.Diff != "" || len(comparison.ChangedPaths) != 0 {
		t.Fatalf("comparison of identical trees=%+v", comparison)
	}
}

func TestChangedPathsSurviveSpecialCharacters(t *testing.T) {
	ctx := context.Background()
	ws := Workspace{}
	dir := gitTestRepo(t)
	specials := []string{
		"Ω-report.txt",                      // non-ASCII filename
		"with space.txt",                    // space
		filepath.FromSlash("see b/ref.txt"), // path containing the ` b/` sequence
		"with\ttab.txt",                     // tab
		"with\nnewline.txt",                 // newline
	}
	for _, name := range specials {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("content\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitTest(t, dir, "add", "-A")
	gitTest(t, dir, "commit", "-q", "-m", "special names")
	base, err := ws.Baseline(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	// Creation, deletion, rename, content change and mode change.
	if err := os.WriteFile(filepath.Join(dir, "new file Ω.txt"), []byte("added\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "Ω-report.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "with space.txt"), filepath.Join(dir, "with space v2.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "with\ttab.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "with\nnewline.txt"), []byte("changed too\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "see b", "ref.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	snapshot, err := ws.Snapshot(ctx, dir, base)
	if err != nil {
		t.Fatal(err)
	}
	comparison, err := ws.Diff(ctx, dir, base, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	got := append([]string(nil), comparison.ChangedPaths...)
	sort.Strings(got)
	want := []string{
		"new file Ω.txt",
		"see b/ref.txt",
		"with\ttab.txt",
		"with\nnewline.txt",
		"with space v2.txt",
		"with space.txt",
		"Ω-report.txt",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("changed paths=%q, want %q", got, want)
	}
	patch, err := ws.Patch(ctx, dir, base, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{"added", "changed", "changed too", "old mode 100644", "new mode 100755"} {
		if !strings.Contains(patch, content) {
			t.Fatalf("patch omitted %q: %q", content, patch)
		}
	}
	if strings.Contains(patch, "similarity index") {
		t.Fatal("rename was represented as a rename instead of deletion and addition")
	}
}

func TestDiffRejectsRealBinaryChanges(t *testing.T) {
	ctx := context.Background()
	ws := Workspace{}
	dir := gitTestRepo(t)
	base, err := ws.Baseline(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte{0x4d, 0x5a, 0x00, 0x01, 0xff, 0x00, 0x00, 0xfe}
	if err := os.WriteFile(filepath.Join(dir, "blob.bin"), payload, 0o644); err != nil {
		t.Fatal(err)
	}
	snapshot, err := ws.Snapshot(ctx, dir, base)
	if err != nil {
		t.Fatal(err)
	}
	comparison, err := ws.Diff(ctx, dir, base, snapshot)
	if err == nil {
		t.Fatalf("expected binary change to be rejected, got %+v", comparison)
	}
	if !strings.Contains(err.Error(), "binary changes are not supported") || !strings.Contains(err.Error(), "blob.bin") {
		t.Fatalf("unsafe or unspecific binary reason: %v", err)
	}
	indexAfter, _, err := command(ctx, dir, nil, "write-tree")
	if err != nil {
		t.Fatal(err)
	}
	if base.Index != strings.TrimSpace(indexAfter) {
		t.Fatal("real index changed while rejecting binary changes")
	}
}

func TestDiffTreatsBinaryMarkersInTextAsText(t *testing.T) {
	ctx := context.Background()
	ws := Workspace{}
	dir := gitTestRepo(t)
	base, err := ws.Baseline(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	content := "GIT binary patch\nBinary files a/x and b/x differ\nliteral 1234\n"
	if err := os.WriteFile(filepath.Join(dir, "notes.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	snapshot, err := ws.Snapshot(ctx, dir, base)
	if err != nil {
		t.Fatal(err)
	}
	comparison, err := ws.Diff(ctx, dir, base, snapshot)
	if err != nil {
		t.Fatalf("text mentioning binary markers must not be rejected: %v", err)
	}
	if !strings.Contains(comparison.Diff, "GIT binary patch") || !strings.Contains(comparison.Diff, "Binary files a/x and b/x differ") {
		t.Fatalf("diff lost the text content: %q", comparison.Diff)
	}
	if !reflect.DeepEqual(comparison.ChangedPaths, []string{"notes.md"}) {
		t.Fatalf("changed paths=%v", comparison.ChangedPaths)
	}
}
