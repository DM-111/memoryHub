package network

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"memoryhub/internal/config"
	"memoryhub/internal/daemon"
)

func TestEndToEndV1DoDChain(t *testing.T) {
	root := t.TempDir()
	t.Cleanup(func() { makeWritableAndRemove(root) })

	hubPaths := config.NewPaths(filepath.Join(root, "hub"))
	nodeAPaths := config.NewPaths(filepath.Join(root, "node-a"))
	nodeBPaths := config.NewPaths(filepath.Join(root, "node-b"))

	// 1. Initialize Lighthouse Hub.
	hubCfg, err := InitHub(hubPaths, InitOptions{
		Name:                "lighthouse",
		ListenAddr:          "tcp://0.0.0.0:22000",
		SyncthingIDOverride: "ST-HUB-0001",
	})
	if err != nil {
		t.Fatalf("InitHub: %v", err)
	}
	if hubCfg.RemoteAccess.Enabled {
		t.Fatal("expected remote_access disabled by default in v1")
	}

	// 2. Node A initializes offline, creates a space with default preset path, and writes offline.
	if _, err := InitNode(nodeAPaths, InitOptions{
		Name:                "mac-office",
		SyncthingIDOverride: "ST-NODE-A",
	}); err != nil {
		t.Fatalf("InitNode A: %v", err)
	}
	_, nodeAMount, err := CreateSpace(nodeAPaths, "work-notes", "")
	if err != nil {
		t.Fatalf("CreateSpace on Node A: %v", err)
	}
	if nodeAMount != nodeAPaths.DefaultSpaceMount("work-notes") {
		t.Fatalf("expected default preset mount %s, got %s", nodeAPaths.DefaultSpaceMount("work-notes"), nodeAMount)
	}
	if err := os.WriteFile(filepath.Join(nodeAMount, "offline-note.md"), []byte("written offline on node A"), 0o644); err != nil {
		t.Fatalf("write offline note: %v", err)
	}

	// 3. Hub issues signed invites for Node A and Node B.
	invA, _, err := CreateInvite(hubPaths, "mac-office", []string{"tcp://1.2.3.4:22000"}, 24*time.Hour)
	if err != nil {
		t.Fatalf("CreateInvite A: %v", err)
	}
	invB, _, err := CreateInvite(hubPaths, "mac-home", []string{"tcp://1.2.3.4:22000"}, 24*time.Hour)
	if err != nil {
		t.Fatalf("CreateInvite B: %v", err)
	}

	// 4. Node A joins with invite (preserving offline space) and Hub registers it.
	rcptA, _, err := Join(nodeAPaths, invA, InitOptions{SyncthingIDOverride: "ST-NODE-A"})
	if err != nil {
		t.Fatalf("Join A: %v", err)
	}
	_, newSpacesA, err := RegisterNode(hubPaths, rcptA)
	if err != nil {
		t.Fatalf("RegisterNode A: %v", err)
	}
	if len(newSpacesA) != 1 || newSpacesA[0] != "work-notes" {
		t.Fatalf("expected Hub to register work-notes, got %v", newSpacesA)
	}

	// 5. Node B joins directly (auto-init) and Hub registers it.
	rcptB, _, err := Join(nodeBPaths, invB, InitOptions{SyncthingIDOverride: "ST-NODE-B"})
	if err != nil {
		t.Fatalf("Join B: %v", err)
	}
	if _, _, err := RegisterNode(hubPaths, rcptB); err != nil {
		t.Fatalf("RegisterNode B: %v", err)
	}

	// Conflict check: Node B cannot take over Node A's space ID.
	if _, _, err := CreateSpace(nodeBPaths, "work-notes", ""); err != nil {
		t.Fatalf("local CreateSpace conflict setup on B: %v", err)
	}
	conflictRcptB, _, err := CreateReceipt(nodeBPaths, "")
	if err != nil {
		t.Fatalf("CreateReceipt B: %v", err)
	}
	if _, _, err := RegisterNode(hubPaths, conflictRcptB); err == nil {
		t.Fatal("expected Hub to reject space ID takeover by Node B")
	}

	// 6. Simulate Syncthing one-way push: Node A store -> Hub receiveonly sync dir.
	copyTree(t, nodeAPaths.StoreSpaceDir("work-notes"), hubPaths.SyncSpaceDir("work-notes"))
	hubLoaded, err := config.Load(hubPaths)
	if err != nil {
		t.Fatalf("reload hub config: %v", err)
	}
	if _, err := daemon.RefreshAllReplicas(hubPaths, hubLoaded); err != nil {
		t.Fatalf("refresh hub replicas: %v", err)
	}

	// Hub sees Node A's note via default preset path ~/.memoryhub/spaces/work-notes (read-only).
	hubNotePath := filepath.Join(hubPaths.DefaultSpaceMount("work-notes"), "offline-note.md")
	got, err := os.ReadFile(hubNotePath)
	if err != nil || string(got) != "written offline on node A" {
		t.Fatalf("Hub read replica failed: %q, err=%v", string(got), err)
	}
	if err := os.WriteFile(hubNotePath, []byte("bad edit"), 0o644); err == nil {
		t.Fatal("expected Hub space replica to be read-only")
	}

	// 7. Hub publishes curated content into Shared (writable on Hub).
	hubSharedFile := filepath.Join(hubPaths.DefaultSharedMount(), "summary.md")
	if err := os.WriteFile(hubSharedFile, []byte("published from Hub Shared"), 0o644); err != nil {
		t.Fatalf("write Hub Shared: %v", err)
	}

	// 8. Simulate Syncthing one-way push: Hub Shared -> Node B receiveonly Shared sync dir.
	copyTree(t, hubPaths.StoreSharedDir(), nodeBPaths.SyncSharedDir())
	nodeBLoaded, err := config.Load(nodeBPaths)
	if err != nil {
		t.Fatalf("reload node B config: %v", err)
	}
	if _, err := daemon.RefreshAllReplicas(nodeBPaths, nodeBLoaded); err != nil {
		t.Fatalf("refresh node B replicas: %v", err)
	}

	// Node B reads Shared via default preset path ~/.memoryhub/shared (read-only).
	nodeBSharedFile := filepath.Join(nodeBPaths.DefaultSharedMount(), "summary.md")
	gotShared, err := os.ReadFile(nodeBSharedFile)
	if err != nil || string(gotShared) != "published from Hub Shared" {
		t.Fatalf("Node B read Shared failed: %q, err=%v", string(gotShared), err)
	}
	if err := os.WriteFile(nodeBSharedFile, []byte("forbidden"), 0o644); err == nil {
		t.Fatal("expected Node B Shared mount to be read-only")
	}

	// Node B cannot mount Shared as writable.
	if _, _, err := MountShared(nodeBPaths, filepath.Join(root, "bad-shared"), true); err == nil {
		t.Fatal("expected writable Shared mount to be rejected on ordinary node")
	}

	// 9. Unmount on Node A removes only local mount; Hub replica and Node A store remain intact.
	if _, err := Unmount(nodeAPaths, nodeAMount); err != nil {
		t.Fatalf("Unmount on Node A: %v", err)
	}
	if _, err := os.Lstat(nodeAMount); !os.IsNotExist(err) {
		t.Fatalf("expected Node A mount removed, err=%v", err)
	}
	if _, err := os.Stat(hubNotePath); err != nil {
		t.Fatalf("expected Hub replica preserved after Node A unmount: %v", err)
	}
	if _, err := os.Stat(filepath.Join(nodeAPaths.StoreSpaceDir("work-notes"), "offline-note.md")); err != nil {
		t.Fatalf("expected Node A underlying store preserved after unmount: %v", err)
	}

	// 10. Status works cleanly after reload (restart persistence).
	st, err := Status(hubPaths)
	if err != nil {
		t.Fatalf("Status Hub: %v", err)
	}
	if st.Role != config.RoleHub || len(st.Peers) != 2 || len(st.Spaces) != 1 {
		t.Fatalf("unexpected Hub status: %+v", st)
	}
}

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dst, err)
	}
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == src {
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(target)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			_ = out.Close()
			return err
		}
		return out.Close()
	})
	if err != nil {
		t.Fatalf("copyTree %s -> %s: %v", src, dst, err)
	}
}

func makeWritableAndRemove(root string) {
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			_ = os.Chmod(path, 0o700)
		} else if d.Type()&os.ModeSymlink == 0 {
			_ = os.Chmod(path, 0o600)
		}
		return nil
	})
	_ = os.RemoveAll(root)
}
