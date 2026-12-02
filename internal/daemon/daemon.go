package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"memoryhub/internal/config"
	"memoryhub/internal/store"
	"memoryhub/internal/syncthing"
)

// RefreshAllReplicas refreshes every read-only replica for the current node role.
func RefreshAllReplicas(paths config.Paths, cfg *config.Config) (int, error) {
	updated := 0
	if cfg.IsHub() {
		for _, sp := range cfg.Spaces {
			if sp.OwnerNodeID == cfg.Identity.ID {
				continue
			}
			changed, err := store.RefreshReadOnlyReplica(
				paths.SyncSpaceDir(sp.ID),
				paths.ReplicaSpaceLink(sp.ID),
				paths.ReplicaSnapshotsDir(),
				"space-"+sp.ID,
			)
			if err != nil {
				return updated, fmt.Errorf("refresh space %s replica: %w", sp.ID, err)
			}
			if changed {
				updated++
			}
		}
		return updated, nil
	}

	// Ordinary node refreshes Shared read-only replica when joined to a Hub.
	if cfg.Hub != nil {
		changed, err := store.RefreshReadOnlyReplica(
			paths.SyncSharedDir(),
			paths.ReplicaSharedLink(),
			paths.ReplicaSnapshotsDir(),
			"shared",
		)
		if err != nil {
			return updated, fmt.Errorf("refresh shared replica: %w", err)
		}
		if changed {
			updated++
		}
	}
	return updated, nil
}

// RunForeground runs the managed Syncthing process and periodic read-only replica refresh loop.
func RunForeground(ctx context.Context, paths config.Paths, logOut io.Writer) error {
	cfg, err := config.Load(paths)
	if err != nil {
		return err
	}
	if err := syncthing.WriteConfigXML(paths, cfg); err != nil {
		return fmt.Errorf("write syncthing config: %w", err)
	}
	if _, err := RefreshAllReplicas(paths, cfg); err != nil {
		return fmt.Errorf("initial replica refresh: %w", err)
	}

	if err := writePID(paths.DaemonPIDPath(), os.Getpid()); err != nil {
		return err
	}
	defer func() { _ = os.Remove(paths.DaemonPIDPath()) }()

	runCtx, stopSignals := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stopSignals()

	stCmd, err := syncthing.StartProcess(runCtx, paths.SyncthingDir(), logOut)
	if err != nil {
		return err
	}

	stDone := make(chan error, 1)
	go func() {
		stDone <- stCmd.Wait()
	}()

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-runCtx.Done():
			if stCmd.Process != nil {
				_ = stCmd.Process.Signal(syscall.SIGTERM)
			}
			select {
			case <-stDone:
			case <-time.After(3 * time.Second):
				if stCmd.Process != nil {
					_ = stCmd.Process.Kill()
				}
			}
			return nil
		case err := <-stDone:
			if runCtx.Err() != nil {
				return nil
			}
			return fmt.Errorf("syncthing exited unexpectedly: %w", err)
		case <-ticker.C:
			latestCfg, err := config.Load(paths)
			if err != nil {
				continue
			}
			_, _ = RefreshAllReplicas(paths, latestCfg)
		}
	}
}

// StartBackground spawns `memoryhub daemon run` detached and records its PID.
func StartBackground(paths config.Paths) (int, error) {
	if pid, alive := RunningPID(paths); alive {
		return pid, nil
	}
	if _, err := syncthing.FindBinary(); err != nil {
		return 0, err
	}
	exe, err := os.Executable()
	if err != nil {
		return 0, fmt.Errorf("resolve executable: %w", err)
	}
	if err := os.MkdirAll(paths.InternalDir(), 0o700); err != nil {
		return 0, err
	}
	logFile, err := os.OpenFile(paths.DaemonLogPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return 0, fmt.Errorf("open daemon log: %w", err)
	}
	defer logFile.Close()

	cmd := exec.Command(exe, "daemon", "run")
	cmd.Env = append(os.Environ(), "MEMORYHUB_HOME="+paths.Home)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("start background daemon: %w", err)
	}
	return cmd.Process.Pid, nil
}

// StopBackground terminates a running background daemon if present.
func StopBackground(paths config.Paths) (bool, error) {
	pid, alive := RunningPID(paths)
	if !alive {
		_ = os.Remove(paths.DaemonPIDPath())
		return false, nil
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false, err
	}
	if err := proc.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return false, fmt.Errorf("signal daemon pid %d: %w", pid, err)
	}
	for i := 0; i < 30; i++ {
		if _, stillAlive := RunningPID(paths); !stillAlive {
			_ = os.Remove(paths.DaemonPIDPath())
			return true, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = proc.Kill()
	_ = os.Remove(paths.DaemonPIDPath())
	return true, nil
}

// RunningPID returns the daemon PID and whether the process is currently alive.
func RunningPID(paths config.Paths) (int, bool) {
	raw, err := os.ReadFile(paths.DaemonPIDPath())
	if err != nil {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		return 0, false
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return 0, false
	}
	if err := proc.Signal(syscall.Signal(0)); err != nil {
		return 0, false
	}
	return pid, true
}

func writePID(path string, pid int) error {
	return os.WriteFile(path, []byte(strconv.Itoa(pid)+"\n"), 0o600)
}
