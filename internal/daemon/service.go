package daemon

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"text/template"

	"memoryhub/internal/config"
	"memoryhub/internal/syncthing"
)

const (
	launchdLabel       = "com.memoryhub.daemon"
	systemdServiceName = "memoryhub.service"
)

type ServiceSpec struct {
	ExePath string
	Home    string
	LogPath string
	User    string
}

type ServiceInstallResult struct {
	Manager     string // "launchd" | "systemd-system" | "systemd-user"
	ServiceFile string
	Started     bool
	Warning     string
}

var launchdPlistTmpl = template.Must(template.New("plist").Parse(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>` + launchdLabel + `</string>
  <key>ProgramArguments</key>
  <array>
    <string>{{.ExePath}}</string>
    <string>daemon</string>
    <string>run</string>
  </array>
  <key>EnvironmentVariables</key>
  <dict>
    <key>MEMORYHUB_HOME</key>
    <string>{{.Home}}</string>
  </dict>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>StandardOutPath</key>
  <string>{{.LogPath}}</string>
  <key>StandardErrorPath</key>
  <string>{{.LogPath}}</string>
</dict>
</plist>
`))

var systemdUnitTmpl = template.Must(template.New("systemd").Parse(`[Unit]
Description=memoryHub background sync daemon
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
Environment="MEMORYHUB_HOME={{.Home}}"
ExecStart={{.ExePath}} daemon run
Restart=always
RestartSec=3
StandardOutput=append:{{.LogPath}}
StandardError=append:{{.LogPath}}

[Install]
WantedBy={{if .User}}default.target{{else}}multi-user.target{{end}}
`))

// RenderLaunchdPlist generates the macOS LaunchAgent plist XML.
func RenderLaunchdPlist(spec ServiceSpec) ([]byte, error) {
	var buf bytes.Buffer
	if err := launchdPlistTmpl.Execute(&buf, spec); err != nil {
		return nil, fmt.Errorf("render launchd plist: %w", err)
	}
	return buf.Bytes(), nil
}

// RenderSystemdUnit generates a Linux systemd unit file (user or system level).
func RenderSystemdUnit(spec ServiceSpec) ([]byte, error) {
	var buf bytes.Buffer
	if err := systemdUnitTmpl.Execute(&buf, spec); err != nil {
		return nil, fmt.Errorf("render systemd unit: %w", err)
	}
	return buf.Bytes(), nil
}

// InstallService generates and enables the native OS background service (launchd on macOS,
// systemd on Linux) so memoryhub starts automatically on boot and stays running.
func InstallService(paths config.Paths) (*ServiceInstallResult, error) {
	if !config.Exists(paths) {
		return nil, fmt.Errorf("memoryhub is not initialized at %s (run 'memoryhub init' or 'memoryhub join' first)", paths.Home)
	}
	if _, err := syncthing.FindBinary(); err != nil {
		return nil, err
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("resolve executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	if err := os.MkdirAll(paths.InternalDir(), 0o700); err != nil {
		return nil, err
	}

	// Stop any manually started background daemon first so we don't run two instances.
	_, _ = StopBackground(paths)

	spec := ServiceSpec{
		ExePath: exe,
		Home:    paths.Home,
		LogPath: paths.DaemonLogPath(),
	}

	switch runtime.GOOS {
	case "darwin":
		return installLaunchd(spec)
	case "linux":
		return installSystemd(spec)
	default:
		return nil, fmt.Errorf("auto-start service install is not supported on %s (use 'memoryhub daemon start')", runtime.GOOS)
	}
}

// UninstallService stops and removes the native OS background service.
func UninstallService() (string, error) {
	switch runtime.GOOS {
	case "darwin":
		return uninstallLaunchd()
	case "linux":
		return uninstallSystemd()
	default:
		return "", fmt.Errorf("auto-start service uninstall is not supported on %s", runtime.GOOS)
	}
}

func launchdPlistPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", launchdLabel+".plist"), nil
}

func installLaunchd(spec ServiceSpec) (*ServiceInstallResult, error) {
	plistPath, err := launchdPlistPath()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(plistPath), 0o755); err != nil {
		return nil, fmt.Errorf("create LaunchAgents dir: %w", err)
	}
	content, err := RenderLaunchdPlist(spec)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(plistPath, content, 0o644); err != nil {
		return nil, fmt.Errorf("write plist: %w", err)
	}

	uid := strconv.Itoa(os.Getuid())
	domain := "gui/" + uid
	// Unload previous registration if present (ignore error if not loaded).
	_ = exec.Command("launchctl", "bootout", domain, plistPath).Run()

	if out, err := exec.Command("launchctl", "bootstrap", domain, plistPath).CombinedOutput(); err != nil {
		// Fallback for older macOS environments.
		if out2, err2 := exec.Command("launchctl", "load", "-w", plistPath).CombinedOutput(); err2 != nil {
			return nil, fmt.Errorf("launchctl load failed: %v (%s) / %v (%s)",
				err, strings.TrimSpace(string(out)), err2, strings.TrimSpace(string(out2)))
		}
	}

	return &ServiceInstallResult{
		Manager:     "launchd",
		ServiceFile: plistPath,
		Started:     true,
	}, nil
}

func uninstallLaunchd() (string, error) {
	plistPath, err := launchdPlistPath()
	if err != nil {
		return "", err
	}
	uid := strconv.Itoa(os.Getuid())
	_ = exec.Command("launchctl", "bootout", "gui/"+uid, plistPath).Run()
	_ = exec.Command("launchctl", "unload", "-w", plistPath).Run()
	if err := os.Remove(plistPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return plistPath, fmt.Errorf("remove plist: %w", err)
	}
	return plistPath, nil
}

func installSystemd(spec ServiceSpec) (*ServiceInstallResult, error) {
	isRoot := os.Geteuid() == 0
	var unitPath, manager string
	var systemctlPrefix []string

	if isRoot {
		manager = "systemd-system"
		unitPath = filepath.Join("/etc/systemd/system", systemdServiceName)
		spec.User = ""
	} else {
		manager = "systemd-user"
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		unitPath = filepath.Join(home, ".config", "systemd", "user", systemdServiceName)
		spec.User = "user"
		systemctlPrefix = []string{"--user"}
	}

	if err := os.MkdirAll(filepath.Dir(unitPath), 0o755); err != nil {
		return nil, fmt.Errorf("create systemd unit dir: %w", err)
	}
	content, err := RenderSystemdUnit(spec)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(unitPath, content, 0o644); err != nil {
		return nil, fmt.Errorf("write systemd unit: %w", err)
	}

	if _, err := exec.LookPath("systemctl"); err != nil {
		return &ServiceInstallResult{
			Manager:     manager,
			ServiceFile: unitPath,
			Started:     false,
			Warning:     "systemctl not found; unit file written, run 'memoryhub daemon start' to start manually",
		}, nil
	}

	runCtl := func(args ...string) (string, error) {
		full := append(append([]string{}, systemctlPrefix...), args...)
		out, err := exec.Command("systemctl", full...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}

	if out, err := runCtl("daemon-reload"); err != nil {
		return &ServiceInstallResult{
			Manager:     manager,
			ServiceFile: unitPath,
			Started:     false,
			Warning:     fmt.Sprintf("systemctl daemon-reload failed (%s); unit file written", out),
		}, nil
	}
	if out, err := runCtl("enable", "--now", systemdServiceName); err != nil {
		return &ServiceInstallResult{
			Manager:     manager,
			ServiceFile: unitPath,
			Started:     false,
			Warning:     fmt.Sprintf("systemctl enable --now failed (%s); unit file written", out),
		}, nil
	}

	// Best-effort enable linger for non-root Linux users so daemon survives SSH logout.
	if !isRoot {
		if user := os.Getenv("USER"); user != "" {
			_ = exec.Command("loginctl", "enable-linger", user).Run()
		}
	}

	return &ServiceInstallResult{
		Manager:     manager,
		ServiceFile: unitPath,
		Started:     true,
	}, nil
}

func uninstallSystemd() (string, error) {
	isRoot := os.Geteuid() == 0
	var unitPath string
	var systemctlPrefix []string

	if isRoot {
		unitPath = filepath.Join("/etc/systemd/system", systemdServiceName)
	} else {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		unitPath = filepath.Join(home, ".config", "systemd", "user", systemdServiceName)
		systemctlPrefix = []string{"--user"}
	}

	if _, err := exec.LookPath("systemctl"); err == nil {
		_ = exec.Command("systemctl", append(append([]string{}, systemctlPrefix...), "disable", "--now", systemdServiceName)...).Run()
	}
	if err := os.Remove(unitPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return unitPath, fmt.Errorf("remove systemd unit: %w", err)
	}
	if _, err := exec.LookPath("systemctl"); err == nil {
		_ = exec.Command("systemctl", append(append([]string{}, systemctlPrefix...), "daemon-reload")...).Run()
	}
	return unitPath, nil
}
