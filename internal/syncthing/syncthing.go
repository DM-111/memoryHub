package syncthing

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"memoryhub/internal/config"
)

const (
	FolderTypeSendOnly    = "sendonly"
	FolderTypeReceiveOnly = "receiveonly"
)

// FindBinary locates the syncthing executable in priority order:
//  1. MEMORYHUB_SYNCTHING_BIN environment variable
//  2. Managed binary under <MEMORYHUB_HOME>/.internal/bin/syncthing
//  3. Sibling binary next to the memoryhub executable
//  4. System PATH
func FindBinary() (string, error) {
	if env := strings.TrimSpace(os.Getenv("MEMORYHUB_SYNCTHING_BIN")); env != "" {
		if _, err := os.Stat(env); err != nil {
			return "", fmt.Errorf("MEMORYHUB_SYNCTHING_BIN=%q not accessible: %w", env, err)
		}
		return env, nil
	}
	if home, err := config.ResolveHome(); err == nil {
		managed := filepath.Join(config.NewPaths(home).InternalDir(), "bin", "syncthing")
		if info, err := os.Stat(managed); err == nil && !info.IsDir() {
			return managed, nil
		}
	}
	if exe, err := os.Executable(); err == nil {
		sibling := filepath.Join(filepath.Dir(exe), "syncthing")
		if info, err := os.Stat(sibling); err == nil && !info.IsDir() {
			return sibling, nil
		}
	}
	bin, err := exec.LookPath("syncthing")
	if err != nil {
		return "", errors.New("syncthing binary not found (run scripts/install.sh, install syncthing, or set MEMORYHUB_SYNCTHING_BIN)")
	}
	return bin, nil
}

// AllocateLocalPort finds an available loopback TCP port for Syncthing's local GUI/API.
func AllocateLocalPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

// EnsureIdentity initializes Syncthing's home directory and returns its Device ID.
// If syncthing is installed, it invokes `syncthing generate` and derives the Device ID from cert.pem.
func EnsureIdentity(stDir string) (string, error) {
	if err := os.MkdirAll(stDir, 0o700); err != nil {
		return "", fmt.Errorf("create syncthing dir: %w", err)
	}
	bin, err := FindBinary()
	if err != nil {
		return "", err
	}

	certPath := filepath.Join(stDir, "cert.pem")
	if _, err := os.Stat(certPath); errors.Is(err, os.ErrNotExist) {
		cmd := exec.Command(bin, "generate", "--home", stDir)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("syncthing generate failed: %w: %s", err, strings.TrimSpace(string(out)))
		}
	}

	return DeviceIDFromCert(certPath)
}

const base32Alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"

// DeviceIDFromCert computes the standard Syncthing Device ID from a PEM certificate file.
func DeviceIDFromCert(certPath string) (string, error) {
	raw, err := os.ReadFile(certPath)
	if err != nil {
		return "", fmt.Errorf("read syncthing cert.pem: %w", err)
	}
	block, _ := pem.Decode(raw)
	if block == nil || len(block.Bytes) == 0 {
		return "", fmt.Errorf("invalid PEM in %s", certPath)
	}
	sum := sha256.Sum256(block.Bytes)
	b32 := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:])
	if len(b32) != 52 {
		return "", fmt.Errorf("unexpected base32 length %d", len(b32))
	}

	var parts []string
	for i := 0; i < 4; i++ {
		chunk := b32[i*13 : (i+1)*13]
		check, err := luhn32CheckDigit(chunk)
		if err != nil {
			return "", err
		}
		full := chunk + string(check)
		parts = append(parts, full[:7], full[7:])
	}
	return strings.Join(parts, "-"), nil
}

func luhn32CheckDigit(s string) (byte, error) {
	factor := 1
	sum := 0
	const n = 32
	for i := 0; i < len(s); i++ {
		codePoint := strings.IndexByte(base32Alphabet, s[i])
		if codePoint < 0 {
			return 0, fmt.Errorf("invalid base32 char %q", s[i])
		}
		addend := factor * codePoint
		if factor == 2 {
			factor = 1
		} else {
			factor = 2
		}
		addend = (addend / n) + (addend % n)
		sum += addend
	}
	remainder := sum % n
	checkCodePoint := (n - remainder) % n
	return base32Alphabet[checkCodePoint], nil
}

// XML structs for generating a clean, deterministic Syncthing config.xml.
type xmlConfig struct {
	XMLName xml.Name    `xml:"configuration"`
	Version int         `xml:"version,attr"`
	Folders []xmlFolder `xml:"folder"`
	Devices []xmlDevice `xml:"device"`
	GUI     xmlGUI      `xml:"gui"`
	Options xmlOptions  `xml:"options"`
}

type xmlFolder struct {
	ID           string            `xml:"id,attr"`
	Label        string            `xml:"label,attr"`
	Path         string            `xml:"path,attr"`
	Type         string            `xml:"type,attr"`
	RescanIntS   int               `xml:"rescanIntervalS,attr"`
	FSWatcher    bool              `xml:"fsWatcherEnabled,attr"`
	MaxConflicts int               `xml:"maxConflicts"`
	Devices      []xmlFolderDevice `xml:"device"`
	Versioning   xmlVersioning     `xml:"versioning"`
}

type xmlFolderDevice struct {
	ID string `xml:"id,attr"`
}

type xmlVersioning struct {
	Type string `xml:"type,attr"`
}

type xmlDevice struct {
	ID        string   `xml:"id,attr"`
	Name      string   `xml:"name,attr"`
	Addresses []string `xml:"address"`
}

type xmlGUI struct {
	Enabled bool   `xml:"enabled,attr"`
	TLS     bool   `xml:"tls,attr"`
	Address string `xml:"address"`
	APIKey  string `xml:"apikey"`
}

type xmlOptions struct {
	ListenAddresses       []string `xml:"listenAddress"`
	GlobalAnnounceEnabled bool     `xml:"globalAnnounceEnabled"`
	LocalAnnounceEnabled  bool     `xml:"localAnnounceEnabled"`
	RelaysEnabled         bool     `xml:"relaysEnabled"`
	StartBrowser          bool     `xml:"startBrowser"`
	URAccepted            int      `xml:"urAccepted"`
	AutoUpgradeIntervalH  int      `xml:"autoUpgradeIntervalH"`
}

// RenderConfigXML builds Syncthing's config.xml strictly enforcing PRD one-way sync rules:
//   - Node owns Spaces -> sendonly to Hub
//   - Hub owns Shared  -> sendonly to all registered Nodes
//   - Hub receives Spaces -> receiveonly from owner Node
//   - Node receives Shared -> receiveonly from Hub
//   - maxConflicts = 0 and versioning disabled on all folders
func RenderConfigXML(paths config.Paths, cfg *config.Config) ([]byte, error) {
	if cfg.Identity.SyncthingID == "" {
		return nil, errors.New("local syncthing ID is empty")
	}

	selfAddrs := []string{"dynamic"}
	if cfg.Syncthing.ListenAddr != "" {
		selfAddrs = []string{cfg.Syncthing.ListenAddr}
	}

	devices := []xmlDevice{
		{
			ID:        cfg.Identity.SyncthingID,
			Name:      cfg.Identity.Name,
			Addresses: selfAddrs,
		},
	}

	var folders []xmlFolder

	if cfg.IsHub() {
		allDeviceIDs := []xmlFolderDevice{{ID: cfg.Identity.SyncthingID}}
		peerByID := make(map[string]config.Peer, len(cfg.Peers))
		for _, p := range cfg.Peers {
			peerByID[p.ID] = p
			addrs := p.Addresses
			if len(addrs) == 0 {
				addrs = []string{"dynamic"}
			}
			devices = append(devices, xmlDevice{
				ID:        p.SyncthingID,
				Name:      p.Name,
				Addresses: addrs,
			})
			allDeviceIDs = append(allDeviceIDs, xmlFolderDevice{ID: p.SyncthingID})
		}

		// Hub sends Shared -> all registered nodes.
		folders = append(folders, xmlFolder{
			ID:           config.SharedFolderID,
			Label:        "Shared",
			Path:         paths.StoreSharedDir(),
			Type:         FolderTypeSendOnly,
			RescanIntS:   60,
			FSWatcher:    true,
			MaxConflicts: 0,
			Devices:      allDeviceIDs,
			Versioning:   xmlVersioning{Type: ""},
		})

		// Hub receives each Space <- its single owner node (or holds it sendonly if owned by Hub).
		for _, sp := range cfg.Spaces {
			if sp.OwnerNodeID == cfg.Identity.ID {
				folders = append(folders, xmlFolder{
					ID:           sp.FolderID,
					Label:        "Space: " + sp.ID,
					Path:         paths.StoreSpaceDir(sp.ID),
					Type:         FolderTypeSendOnly,
					RescanIntS:   60,
					FSWatcher:    true,
					MaxConflicts: 0,
					Devices:      []xmlFolderDevice{{ID: cfg.Identity.SyncthingID}},
					Versioning:   xmlVersioning{Type: ""},
				})
				continue
			}
			owner, ok := peerByID[sp.OwnerNodeID]
			if !ok {
				continue
			}
			folders = append(folders, xmlFolder{
				ID:           sp.FolderID,
				Label:        "Space: " + sp.ID,
				Path:         paths.SyncSpaceDir(sp.ID),
				Type:         FolderTypeReceiveOnly,
				RescanIntS:   60,
				FSWatcher:    true,
				MaxConflicts: 0,
				Devices: []xmlFolderDevice{
					{ID: cfg.Identity.SyncthingID},
					{ID: owner.SyncthingID},
				},
				Versioning: xmlVersioning{Type: ""},
			})
		}
	} else {
		// Ordinary Node: only talks to Hub (never to other Nodes).
		hubDevices := []xmlFolderDevice{{ID: cfg.Identity.SyncthingID}}
		if cfg.Hub != nil {
			addrs := cfg.Hub.Addresses
			if len(addrs) == 0 {
				addrs = []string{"dynamic"}
			}
			devices = append(devices, xmlDevice{
				ID:        cfg.Hub.SyncthingID,
				Name:      cfg.Hub.Name,
				Addresses: addrs,
			})
			hubDevices = append(hubDevices, xmlFolderDevice{ID: cfg.Hub.SyncthingID})

			// Node receives Shared <- Hub.
			folders = append(folders, xmlFolder{
				ID:           config.SharedFolderID,
				Label:        "Shared",
				Path:         paths.SyncSharedDir(),
				Type:         FolderTypeReceiveOnly,
				RescanIntS:   60,
				FSWatcher:    true,
				MaxConflicts: 0,
				Devices:      hubDevices,
				Versioning:   xmlVersioning{Type: ""},
			})
		}

		// Node sends its own Spaces -> Hub.
		for _, sp := range cfg.Spaces {
			if sp.OwnerNodeID != cfg.Identity.ID {
				continue
			}
			folders = append(folders, xmlFolder{
				ID:           sp.FolderID,
				Label:        "Space: " + sp.ID,
				Path:         paths.StoreSpaceDir(sp.ID),
				Type:         FolderTypeSendOnly,
				RescanIntS:   60,
				FSWatcher:    true,
				MaxConflicts: 0,
				Devices:      hubDevices,
				Versioning:   xmlVersioning{Type: ""},
			})
		}
	}

	listenAddr := cfg.Syncthing.ListenAddr
	if listenAddr == "" {
		listenAddr = "default"
	}
	guiAddr := cfg.Syncthing.GUIAddr
	if guiAddr == "" {
		guiAddr = "127.0.0.1:8384"
	}

	xc := xmlConfig{
		Version: 37,
		Folders: folders,
		Devices: devices,
		GUI: xmlGUI{
			Enabled: true,
			TLS:     false,
			Address: guiAddr,
			APIKey:  cfg.Syncthing.APIKey,
		},
		Options: xmlOptions{
			ListenAddresses:       []string{listenAddr},
			GlobalAnnounceEnabled: false,
			LocalAnnounceEnabled:  true,
			RelaysEnabled:         true,
			StartBrowser:          false,
			URAccepted:            -1,
			AutoUpgradeIntervalH:  0,
		},
	}

	body, err := xml.MarshalIndent(xc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal syncthing config.xml: %w", err)
	}
	return append([]byte(xml.Header), append(body, '\n')...), nil
}

// WriteConfigXML renders and atomically writes syncthing/config.xml.
func WriteConfigXML(paths config.Paths, cfg *config.Config) error {
	if err := os.MkdirAll(paths.SyncthingDir(), 0o700); err != nil {
		return fmt.Errorf("create syncthing dir: %w", err)
	}
	// Ensure all folder paths exist before Syncthing starts so it creates .stfolder cleanly.
	if cfg.IsHub() {
		if err := os.MkdirAll(paths.StoreSharedDir(), 0o755); err != nil {
			return err
		}
		for _, sp := range cfg.Spaces {
			dir := paths.SyncSpaceDir(sp.ID)
			if sp.OwnerNodeID == cfg.Identity.ID {
				dir = paths.StoreSpaceDir(sp.ID)
			}
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
	} else {
		if cfg.Hub != nil {
			if err := os.MkdirAll(paths.SyncSharedDir(), 0o755); err != nil {
				return err
			}
		}
		for _, sp := range cfg.Spaces {
			if sp.OwnerNodeID == cfg.Identity.ID {
				if err := os.MkdirAll(paths.StoreSpaceDir(sp.ID), 0o755); err != nil {
					return err
				}
			}
		}
	}

	data, err := RenderConfigXML(paths, cfg)
	if err != nil {
		return err
	}
	target := filepath.Join(paths.SyncthingDir(), "config.xml")
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("write temp config.xml: %w", err)
	}
	return os.Rename(tmp, target)
}

// Client talks to the managed local Syncthing REST API.
type Client struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

func NewClient(cfg config.SyncthingConfig) *Client {
	return &Client{
		BaseURL: "http://" + cfg.GUIAddr,
		APIKey:  cfg.APIKey,
		HTTP:    &http.Client{Timeout: 3 * time.Second},
	}
}

func (c *Client) do(ctx context.Context, method, path string, body io.Reader) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("X-API-Key", c.APIKey)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return b, resp.StatusCode, nil
}

func (c *Client) Ping(ctx context.Context) error {
	_, code, err := c.do(ctx, http.MethodGet, "/rest/system/ping", nil)
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("syncthing ping returned HTTP %d", code)
	}
	return nil
}

// Restart asks a running Syncthing instance to reload its config.xml.
func (c *Client) Restart(ctx context.Context) error {
	_, code, err := c.do(ctx, http.MethodPost, "/rest/system/restart", bytes.NewReader(nil))
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("syncthing restart returned HTTP %d", code)
	}
	return nil
}

type FolderStatus struct {
	State       string `json:"state"`
	GlobalFiles int    `json:"globalFiles"`
	LocalFiles  int    `json:"localFiles"`
	NeedFiles   int    `json:"needFiles"`
}

func (c *Client) FolderStatus(ctx context.Context, folderID string) (*FolderStatus, error) {
	q := url.Values{}
	q.Set("folder", folderID)
	b, code, err := c.do(ctx, http.MethodGet, "/rest/db/status?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("folder status HTTP %d: %s", code, strings.TrimSpace(string(b)))
	}
	var st FolderStatus
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

type ConnectionsResp struct {
	Connections map[string]struct {
		Connected bool   `json:"connected"`
		Address   string `json:"address"`
	} `json:"connections"`
}

func (c *Client) Connections(ctx context.Context) (*ConnectionsResp, error) {
	b, code, err := c.do(ctx, http.MethodGet, "/rest/system/connections", nil)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("connections HTTP %d", code)
	}
	var resp ConnectionsResp
	if err := json.Unmarshal(b, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// StartProcess launches the managed Syncthing process bound to stDir.
func StartProcess(ctx context.Context, stDir string, logOut io.Writer) (*exec.Cmd, error) {
	bin, err := FindBinary()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, bin,
		"serve",
		"--no-browser",
		"--no-restart",
		"--home", stDir,
	)
	cmd.Stdout = logOut
	cmd.Stderr = logOut
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start syncthing: %w", err)
	}
	return cmd, nil
}
