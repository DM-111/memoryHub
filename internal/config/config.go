package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	RoleHub  = "hub"
	RoleNode = "node"

	TargetKindSpace  = "space"
	TargetKindShared = "shared"

	ModeRW = "rw"
	ModeRO = "ro"

	SharedFolderID = "mhub-shared"
)

var validSpaceID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

// Paths holds all resolved filesystem locations under a memoryHub home directory.
type Paths struct {
	Home string
}

// ResolveHome returns MEMORYHUB_HOME if set, otherwise ~/.memoryhub.
func ResolveHome() (string, error) {
	if env := strings.TrimSpace(os.Getenv("MEMORYHUB_HOME")); env != "" {
		return filepath.Abs(env)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home: %w", err)
	}
	return filepath.Join(home, ".memoryhub"), nil
}

func NewPaths(home string) Paths {
	return Paths{Home: home}
}

func (p Paths) DefaultSharedMount() string {
	return filepath.Join(p.Home, "shared")
}

func (p Paths) DefaultSpacesDir() string {
	return filepath.Join(p.Home, "spaces")
}

func (p Paths) DefaultSpaceMount(spaceID string) string {
	return filepath.Join(p.DefaultSpacesDir(), spaceID)
}

func (p Paths) InternalDir() string {
	return filepath.Join(p.Home, ".internal")
}

func (p Paths) ConfigPath() string {
	return filepath.Join(p.InternalDir(), "config.json")
}

func (p Paths) KeysDir() string {
	return filepath.Join(p.InternalDir(), "keys")
}

func (p Paths) SyncthingDir() string {
	return filepath.Join(p.InternalDir(), "syncthing")
}

func (p Paths) StoreDir() string {
	return filepath.Join(p.InternalDir(), "store")
}

func (p Paths) StoreSpaceDir(spaceID string) string {
	return filepath.Join(p.StoreDir(), "spaces", spaceID)
}

func (p Paths) StoreSharedDir() string {
	return filepath.Join(p.StoreDir(), "shared")
}

func (p Paths) SyncDir() string {
	return filepath.Join(p.InternalDir(), "sync")
}

func (p Paths) SyncSpaceDir(spaceID string) string {
	return filepath.Join(p.SyncDir(), "spaces", spaceID)
}

func (p Paths) SyncSharedDir() string {
	return filepath.Join(p.SyncDir(), "shared")
}

func (p Paths) ReplicasDir() string {
	return filepath.Join(p.InternalDir(), "replicas")
}

func (p Paths) ReplicaSpaceLink(spaceID string) string {
	return filepath.Join(p.ReplicasDir(), "spaces", spaceID)
}

func (p Paths) ReplicaSharedLink() string {
	return filepath.Join(p.ReplicasDir(), "shared")
}

func (p Paths) ReplicaSnapshotsDir() string {
	return filepath.Join(p.ReplicasDir(), ".snapshots")
}

func (p Paths) DaemonPIDPath() string {
	return filepath.Join(p.InternalDir(), "daemon.pid")
}

func (p Paths) DaemonLogPath() string {
	return filepath.Join(p.InternalDir(), "daemon.log")
}

// SpaceFolderID returns the canonical Syncthing folder ID for a space.
func SpaceFolderID(spaceID string) string {
	return "mhub-space-" + spaceID
}

// ValidateSpaceID checks that spaceID is a safe, stable identifier.
func ValidateSpaceID(spaceID string) error {
	if spaceID == "" {
		return errors.New("space ID cannot be empty")
	}
	if strings.EqualFold(spaceID, "shared") {
		return errors.New("space ID 'shared' is reserved")
	}
	if !validSpaceID.MatchString(spaceID) {
		return fmt.Errorf("invalid space ID %q: must match %s", spaceID, validSpaceID.String())
	}
	return nil
}

type Identity struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Role        string    `json:"role"`
	NetworkID   string    `json:"network_id,omitempty"`
	PublicKey   string    `json:"public_key"`
	SyncthingID string    `json:"syncthing_id"`
	ListenAddr  string    `json:"listen_addr,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

type Peer struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	PublicKey    string    `json:"public_key"`
	SyncthingID  string    `json:"syncthing_id"`
	Addresses    []string  `json:"addresses,omitempty"`
	RegisteredAt time.Time `json:"registered_at"`
}

type PendingInvite struct {
	InviteID  string    `json:"invite_id"`
	NodeName  string    `json:"node_name"`
	IssuedAt  time.Time `json:"issued_at"`
	ExpiresAt time.Time `json:"expires_at"`
	Used      bool      `json:"used"`
}

type Space struct {
	ID          string    `json:"id"`
	OwnerNodeID string    `json:"owner_node_id"`
	FolderID    string    `json:"folder_id"`
	Registered  bool      `json:"registered"`
	CreatedAt   time.Time `json:"created_at"`
}

type Mount struct {
	Path       string `json:"path"`
	TargetKind string `json:"target_kind"`
	SpaceID    string `json:"space_id,omitempty"`
	Mode       string `json:"mode"`
}

type SyncthingConfig struct {
	GUIAddr    string `json:"gui_addr"`
	APIKey     string `json:"api_key"`
	ListenAddr string `json:"listen_addr"`
}

// RemoteConnectionGrant binds access to a connection ID, never to an Agent name.
type RemoteConnectionGrant struct {
	ConnectionID  string   `json:"connection_id"`
	ReadAllSpaces bool     `json:"read_all_spaces"`
	ReadSpaces    []string `json:"read_spaces,omitempty"`
	WriteSpaces   []string `json:"write_spaces,omitempty"`
}

// RemoteAccessConfig is preserved in v1 schema and kept disabled in v1 runtime.
type RemoteAccessConfig struct {
	Enabled     bool                    `json:"enabled"`
	Connections []RemoteConnectionGrant `json:"connections,omitempty"`
}

type Config struct {
	Version      int                `json:"version"`
	Identity     Identity           `json:"identity"`
	Hub          *Peer              `json:"hub,omitempty"`
	Peers        []Peer             `json:"peers,omitempty"`
	Invites      []PendingInvite    `json:"invites,omitempty"`
	Spaces       []Space            `json:"spaces,omitempty"`
	Mounts       []Mount            `json:"mounts,omitempty"`
	Syncthing    SyncthingConfig    `json:"syncthing"`
	RemoteAccess RemoteAccessConfig `json:"remote_access"`
}

func (c *Config) IsHub() bool {
	return c.Identity.Role == RoleHub
}

func (c *Config) IsNode() bool {
	return c.Identity.Role == RoleNode
}

func (c *Config) FindSpace(spaceID string) *Space {
	for i := range c.Spaces {
		if c.Spaces[i].ID == spaceID {
			return &c.Spaces[i]
		}
	}
	return nil
}

func (c *Config) FindPeer(nodeID string) *Peer {
	for i := range c.Peers {
		if c.Peers[i].ID == nodeID {
			return &c.Peers[i]
		}
	}
	return nil
}

func (c *Config) FindInvite(inviteID string) *PendingInvite {
	for i := range c.Invites {
		if c.Invites[i].InviteID == inviteID {
			return &c.Invites[i]
		}
	}
	return nil
}

// Validate enforces PRD invariants on config state.
func (c *Config) Validate() error {
	if c.Identity.Role != RoleHub && c.Identity.Role != RoleNode {
		return fmt.Errorf("invalid role %q", c.Identity.Role)
	}
	if c.Identity.ID == "" {
		return errors.New("identity ID is required")
	}
	seenSpaces := make(map[string]struct{}, len(c.Spaces))
	for _, s := range c.Spaces {
		if err := ValidateSpaceID(s.ID); err != nil {
			return err
		}
		if _, dup := seenSpaces[s.ID]; dup {
			return fmt.Errorf("duplicate space ID %q", s.ID)
		}
		seenSpaces[s.ID] = struct{}{}
	}
	if err := c.validateRemoteAccess(); err != nil {
		return err
	}
	return nil
}

func (c *Config) validateRemoteAccess() error {
	if c.RemoteAccess.Enabled {
		return errors.New("remote_access must remain disabled in v1")
	}
	for _, conn := range c.RemoteAccess.Connections {
		if strings.TrimSpace(conn.ConnectionID) == "" {
			return errors.New("remote_access connection_id cannot be empty")
		}
		for _, ws := range conn.WriteSpaces {
			if strings.ContainsAny(ws, "*?") {
				return fmt.Errorf("wildcard write permission %q is forbidden", ws)
			}
			if ws == TargetKindShared {
				if !c.IsHub() {
					return errors.New("write permission on shared is only allowed on Hub")
				}
				continue
			}
			sp := c.FindSpace(ws)
			if sp == nil {
				return fmt.Errorf("write permission references unknown space %q", ws)
			}
			if sp.OwnerNodeID != c.Identity.ID {
				return fmt.Errorf("write permission on space %q requires this node to be its sender", ws)
			}
		}
	}
	return nil
}

// Exists reports whether config.json exists under the given paths.
func Exists(paths Paths) bool {
	_, err := os.Stat(paths.ConfigPath())
	return err == nil
}

// Load reads and validates config.json.
func Load(paths Paths) (*Config, error) {
	data, err := os.ReadFile(paths.ConfigPath())
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	return &cfg, nil
}

// Save atomically writes config.json with 0600 permissions.
func Save(paths Paths, cfg *Config) error {
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}
	if err := os.MkdirAll(paths.InternalDir(), 0o700); err != nil {
		return fmt.Errorf("create internal dir: %w", err)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	data = append(data, '\n')

	tmp := paths.ConfigPath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("write temp config: %w", err)
	}
	if err := os.Rename(tmp, paths.ConfigPath()); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("commit config: %w", err)
	}
	return nil
}
