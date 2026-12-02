package store

import (
	"os"
	"path/filepath"
	"testing"

	"memoryhub/internal/config"
)

func TestMountSafetyAndUnmountPreservesData(t *testing.T) {
	tmp := t.TempDir()
	paths := config.NewPaths(filepath.Join(tmp, "home"))
	if err := EnsureBaseDirs(paths); err != nil {
		t.Fatalf("EnsureBaseDirs: %v", err)
	}

	spaceStore := paths.StoreSpaceDir("notes")
	if err := os.MkdirAll(spaceStore, 0o755); err != nil {
		t.Fatalf("mkdir space store: %v", err)
	}
	noteFile := filepath.Join(spaceStore, "hello.md")
	if err := os.WriteFile(noteFile, []byte("hello world"), 0o644); err != nil {
		t.Fatalf("write note: %v", err)
	}

	// Missing parent must fail.
	if _, err := Mount(filepath.Join(tmp, "nonexistent", "mount"), spaceStore); err == nil {
		t.Fatal("expected Mount to fail when parent does not exist")
	}

	// Existing target path must not be overwritten.
	existing := filepath.Join(tmp, "existing")
	if err := os.WriteFile(existing, []byte("keep"), 0o644); err != nil {
		t.Fatalf("write existing: %v", err)
	}
	if _, err := Mount(existing, spaceStore); err == nil {
		t.Fatal("expected Mount to refuse overwriting existing file")
	}

	// Valid mount works and exposes file.
	mount1 := paths.DefaultSpaceMount("notes")
	if _, err := Mount(mount1, spaceStore); err != nil {
		t.Fatalf("Mount default: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(mount1, "hello.md"))
	if err != nil || string(data) != "hello world" {
		t.Fatalf("read via mount failed: %q, %v", string(data), err)
	}

	// Unmount removes only symlink, data remains intact.
	if _, err := Unmount(mount1); err != nil {
		t.Fatalf("Unmount: %v", err)
	}
	if _, err := os.Lstat(mount1); !os.IsNotExist(err) {
		t.Fatalf("expected mount symlink removed, got err=%v", err)
	}
	if _, err := os.Stat(noteFile); err != nil {
		t.Fatalf("expected underlying note preserved: %v", err)
	}
}

func TestRefreshReadOnlyReplica(t *testing.T) {
	tmp := t.TempDir()
	t.Cleanup(func() { _ = forceRemoveAll(tmp) })
	paths := config.NewPaths(filepath.Join(tmp, "home"))
	if err := EnsureBaseDirs(paths); err != nil {
		t.Fatalf("EnsureBaseDirs: %v", err)
	}

	syncDir := paths.SyncSharedDir()
	if err := os.MkdirAll(filepath.Join(syncDir, "sub"), 0o755); err != nil {
		t.Fatalf("mkdir syncDir: %v", err)
	}
	// Syncthing internal files must be filtered out of replicas.
	if err := os.WriteFile(filepath.Join(syncDir, ".stfolder"), nil, 0o644); err != nil {
		t.Fatalf("write .stfolder: %v", err)
	}
	if err := os.WriteFile(filepath.Join(syncDir, "sub", "pub.md"), []byte("v1"), 0o644); err != nil {
		t.Fatalf("write pub.md: %v", err)
	}

	replicaLink := paths.ReplicaSharedLink()
	changed, err := RefreshReadOnlyReplica(syncDir, replicaLink, paths.ReplicaSnapshotsDir(), "shared")
	if err != nil || !changed {
		t.Fatalf("first refresh: changed=%v err=%v", changed, err)
	}

	// Second refresh with no changes is a no-op.
	changed, err = RefreshReadOnlyReplica(syncDir, replicaLink, paths.ReplicaSnapshotsDir(), "shared")
	if err != nil || changed {
		t.Fatalf("second refresh expected no change: changed=%v err=%v", changed, err)
	}

	// .stfolder is hidden from replica.
	if _, err := os.Stat(filepath.Join(replicaLink, ".stfolder")); !os.IsNotExist(err) {
		t.Fatalf("expected .stfolder excluded from replica")
	}

	// Replica file is readable and read-only.
	pubPath := filepath.Join(replicaLink, "sub", "pub.md")
	got, err := os.ReadFile(pubPath)
	if err != nil || string(got) != "v1" {
		t.Fatalf("read replica pub.md: %q %v", string(got), err)
	}
	if err := os.WriteFile(pubPath, []byte("oops"), 0o644); err == nil {
		t.Fatal("expected writing to read-only replica file to fail")
	}

	// Updating syncDir and refreshing updates replica atomically.
	if err := os.WriteFile(filepath.Join(syncDir, "sub", "pub.md"), []byte("v2"), 0o644); err != nil {
		t.Fatalf("update pub.md: %v", err)
	}
	changed, err = RefreshReadOnlyReplica(syncDir, replicaLink, paths.ReplicaSnapshotsDir(), "shared")
	if err != nil || !changed {
		t.Fatalf("third refresh expected change: changed=%v err=%v", changed, err)
	}
	got, err = os.ReadFile(pubPath)
	if err != nil || string(got) != "v2" {
		t.Fatalf("read updated replica pub.md: %q %v", string(got), err)
	}
}
