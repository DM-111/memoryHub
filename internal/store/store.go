package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"memoryhub/internal/config"
)

// EnsureBaseDirs creates the standard directory skeleton under MEMORYHUB_HOME.
func EnsureBaseDirs(paths config.Paths) error {
	dirs := []string{
		paths.Home,
		paths.DefaultSpacesDir(),
		paths.InternalDir(),
		paths.KeysDir(),
		paths.SyncthingDir(),
		filepath.Join(paths.StoreDir(), "spaces"),
		filepath.Join(paths.SyncDir(), "spaces"),
		filepath.Join(paths.ReplicasDir(), "spaces"),
		paths.ReplicaSnapshotsDir(),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return fmt.Errorf("create dir %s: %w", d, err)
		}
	}
	return nil
}

// Mount creates a user-facing symlink at mountPath pointing to targetPath.
// PRD constraints:
//   - parent directory must already exist
//   - mountPath must not overwrite any existing file, directory, or symlink
func Mount(mountPath, targetPath string) (string, error) {
	absMount, err := filepath.Abs(mountPath)
	if err != nil {
		return "", fmt.Errorf("resolve mount path: %w", err)
	}
	absTarget, err := filepath.Abs(targetPath)
	if err != nil {
		return "", fmt.Errorf("resolve target path: %w", err)
	}

	parent := filepath.Dir(absMount)
	parentInfo, err := os.Stat(parent)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("mount parent directory does not exist: %s", parent)
		}
		return "", fmt.Errorf("stat mount parent %s: %w", parent, err)
	}
	if !parentInfo.IsDir() {
		return "", fmt.Errorf("mount parent is not a directory: %s", parent)
	}

	if _, err := os.Lstat(absMount); err == nil {
		return "", fmt.Errorf("mount path already exists and will not be overwritten: %s", absMount)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("check mount path %s: %w", absMount, err)
	}

	if err := os.Symlink(absTarget, absMount); err != nil {
		return "", fmt.Errorf("create mount symlink %s -> %s: %w", absMount, absTarget, err)
	}
	return absMount, nil
}

// Unmount removes a symlink mount entry without touching the underlying store or replicas.
func Unmount(mountPath string) (string, error) {
	absMount, err := filepath.Abs(mountPath)
	if err != nil {
		return "", fmt.Errorf("resolve mount path: %w", err)
	}
	info, err := os.Lstat(absMount)
	if err != nil {
		return "", fmt.Errorf("stat mount path %s: %w", absMount, err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return "", fmt.Errorf("refusing to unmount non-symlink path: %s", absMount)
	}
	if err := os.Remove(absMount); err != nil {
		return "", fmt.Errorf("remove mount %s: %w", absMount, err)
	}
	return absMount, nil
}

// RefreshReadOnlyReplica mirrors syncDir into an immutable read-only snapshot (0555 dirs / 0444 files)
// and atomically swaps replicaLink to point to the new snapshot.
// Returns (changed, error).
func RefreshReadOnlyReplica(syncDir, replicaLink, snapshotsDir, snapKey string) (bool, error) {
	if err := os.MkdirAll(syncDir, 0o755); err != nil {
		return false, fmt.Errorf("ensure sync dir: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(replicaLink), 0o755); err != nil {
		return false, fmt.Errorf("ensure replica link dir: %w", err)
	}
	if err := os.MkdirAll(snapshotsDir, 0o755); err != nil {
		return false, fmt.Errorf("ensure snapshots dir: %w", err)
	}

	srcDigest, err := dirDigest(syncDir)
	if err != nil {
		return false, fmt.Errorf("digest sync dir: %w", err)
	}

	prevTarget, prevErr := os.Readlink(replicaLink)
	if prevErr == nil {
		if prevDigest, err := dirDigest(prevTarget); err == nil && prevDigest == srcDigest {
			return false, nil
		}
	}

	snapName := fmt.Sprintf("%s-%d", sanitizeSnapKey(snapKey), time.Now().UnixNano())
	snapDir := filepath.Join(snapshotsDir, snapName)
	if err := os.MkdirAll(snapDir, 0o755); err != nil {
		return false, fmt.Errorf("create snapshot dir: %w", err)
	}

	if err := copyFilteredTree(syncDir, snapDir); err != nil {
		_ = forceRemoveAll(snapDir)
		return false, fmt.Errorf("copy sync tree: %w", err)
	}
	if err := makeReadOnlyTree(snapDir); err != nil {
		_ = forceRemoveAll(snapDir)
		return false, fmt.Errorf("apply read-only permissions: %w", err)
	}

	tmpLink := fmt.Sprintf("%s.tmp-%d", replicaLink, time.Now().UnixNano())
	if err := os.Symlink(snapDir, tmpLink); err != nil {
		_ = forceRemoveAll(snapDir)
		return false, fmt.Errorf("create temp replica symlink: %w", err)
	}
	if err := os.Rename(tmpLink, replicaLink); err != nil {
		_ = os.Remove(tmpLink)
		_ = forceRemoveAll(snapDir)
		return false, fmt.Errorf("swap replica symlink: %w", err)
	}

	if prevErr == nil && strings.HasPrefix(prevTarget, snapshotsDir) && prevTarget != snapDir {
		_ = forceRemoveAll(prevTarget)
	}
	return true, nil
}

func isSyncthingInternal(name string) bool {
	return name == ".stfolder" ||
		name == ".stignore" ||
		name == ".stversions" ||
		strings.HasPrefix(name, ".syncthing.")
}

func sanitizeSnapKey(k string) string {
	return strings.NewReplacer("/", "_", "\\", "_", " ", "_").Replace(k)
}

func dirDigest(root string) (string, error) {
	var entries []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		if isSyncthingInternal(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			target, _ := os.Readlink(path)
			entries = append(entries, fmt.Sprintf("L|%s|%s", rel, target))
			return nil
		}
		if d.IsDir() {
			entries = append(entries, fmt.Sprintf("D|%s", rel))
			return nil
		}
		// Hash regular file contents for exact replica change detection.
		h, err := fileSHA256(path)
		if err != nil {
			return err
		}
		entries = append(entries, fmt.Sprintf("F|%s|%d|%s", rel, info.Size(), h))
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(entries)
	sum := sha256.Sum256([]byte(strings.Join(entries, "\n")))
	return hex.EncodeToString(sum[:]), nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func copyFilteredTree(srcRoot, dstRoot string) error {
	return filepath.WalkDir(srcRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == srcRoot {
			return nil
		}
		if isSyncthingInternal(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(srcRoot, path)
		if err != nil {
			return err
		}
		dst := filepath.Join(dstRoot, rel)

		if d.Type()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(target, dst)
		}
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		return copyFile(path, dst)
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func makeReadOnlyTree(root string) error {
	var dirs []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			dirs = append(dirs, path)
			return nil
		}
		return os.Chmod(path, 0o444)
	})
	if err != nil {
		return err
	}
	// Chmod directories bottom-up so parent remains writable while modifying children.
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.Chmod(dirs[i], 0o555); err != nil {
			return err
		}
	}
	return nil
}

func forceRemoveAll(root string) error {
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
	return os.RemoveAll(root)
}
