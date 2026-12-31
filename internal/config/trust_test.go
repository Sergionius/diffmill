package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrustStoreRoundTripAndIsolation(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir()
	store := NewTrustStore(filepath.Join(t.TempDir(), "diffmill", "trust"))
	if err := store.Save(root, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	ok, err := store.Trusted(root, strings.Repeat("a", 64))
	if err != nil || !ok {
		t.Fatalf("trusted=%v err=%v", ok, err)
	}
	if ok, _ := store.Trusted(root, strings.Repeat("b", 64)); ok {
		t.Fatal("different hash trusted")
	}
	if ok, _ := store.Trusted(other, strings.Repeat("a", 64)); ok {
		t.Fatal("different root trusted")
	}
	data, err := os.ReadFile(store.Path(root))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "diffmill.yaml") {
		t.Fatal("record contains configuration content")
	}
	if info, err := os.Stat(store.Path(root)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode=%v err=%v", info.Mode(), err)
	}
}

func TestTrustStoreSourceTreeIsPartOfEvidenceTrust(t *testing.T) {
	root := t.TempDir()
	store := NewTrustStore(filepath.Join(t.TempDir(), "trust"))
	hash := strings.Repeat("a", 64)
	if err := store.SaveWithSourceTree(root, hash, "tree-a"); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.TrustedWithSourceTree(root, hash, "tree-a"); err != nil || !ok {
		t.Fatalf("trusted=%v err=%v", ok, err)
	}
	if ok, _ := store.TrustedWithSourceTree(root, hash, "tree-b"); ok {
		t.Fatal("changed source tree retained trust")
	}
	if ok, _ := store.Trusted(root, hash); ok {
		t.Fatal("legacy trust unexpectedly accepted evidence trust")
	}
}

func TestTrustStoreRejectsUnsafeRecord(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(t.TempDir(), "trust")
	store := NewTrustStore(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path(root), []byte(`{"version":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.Trusted(root, strings.Repeat("a", 64)); ok || err == nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}
