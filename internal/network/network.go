package network

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"memoryhub/internal/config"
	"memoryhub/internal/crypto"
	"memoryhub/internal/daemon"
	"memoryhub/internal/store"
	"memoryhub/internal/syncthing"
)

type InitOptions struct {
	Name                string
	ListenAddr          string
	SyncthingIDOverride string // Optional for tests when syncthing binary is absent.
}

// InitHub initializes a Lighthouse Hub node and sets up the default writable ~/.memoryhub/shared mount.
func InitHub(paths config.Paths, opts InitOptions) (*config.Config, error) {
	if config.Exists(paths) {
		return nil, fmt.Errorf("memoryhub is already initialized at %s", paths.Home)
	}
	if err := store.EnsureBaseDirs(paths); err != nil {
		return nil, err
	}

	name := strings.TrimSpace(opts.Name)
	if name == "" {
		if h, err := os.Hostname(); err == nil && h != "" {
			name = h
		} else {
			name = "hub"
		}
	}

	pub, _, err := crypto.EnsureKeyPair(paths.KeysDir())
	if err != nil {
		return nil, err
	}

	stID, err := resolveSyncthingID(paths.SyncthingDir(), opts.SyncthingIDOverride)
	if err != nil {
		return nil, err
	}

	port, err := syncthing.AllocateLocalPort()
	if err != nil {
		return nil, fmt.Errorf("allocate local gui port: %w", err)
	}
	apiKey, err := crypto.RandomHex(16)
	if err != nil {
		return nil, err
	}
	nodeID, err := crypto.RandomHex(8)
	if err != nil {
		return nil, err
	}
	netID, err := crypto.RandomHex(8)
	if err != nil {
		return nil, err
	}

	listenAddr := strings.TrimSpace(opts.ListenAddr)
	if listenAddr == "" {
		listenAddr = "tcp://0.0.0.0:22000"
	}

	if err := os.MkdirAll(paths.StoreSharedDir(), 0o755); err != nil {
		return nil, fmt.Errorf("create shared store dir: %w", err)
	}
	sharedMount, err := store.Mount(paths.DefaultSharedMount(), paths.StoreSharedDir())
	if err != nil {
		return nil, fmt.Errorf("mount default shared dir: %w", err)
	}

	cfg := &config.Config{
		Version: 1,
		Identity: config.Identity{
			ID:          "hub_" + nodeID,
			Name:        name,
			Role:        config.RoleHub,
			NetworkID:   "net_" + netID,
			PublicKey:   crypto.EncodePublicKey(pub),
			SyncthingID: stID,
			ListenAddr:  listenAddr,
			CreatedAt:   time.Now().UTC(),
		},
		Mounts: []config.Mount{
			{
				Path:       sharedMount,
				TargetKind: config.TargetKindShared,
				Mode:       config.ModeRW,
			},
		},
		Syncthing: config.SyncthingConfig{
			GUIAddr:    fmt.Sprintf("127.0.0.1:%d", port),
			APIKey:     apiKey,
			ListenAddr: listenAddr,
		},
		RemoteAccess: config.RemoteAccessConfig{
			Enabled: false,
		},
	}

	if err := config.Save(paths, cfg); err != nil {
		return nil, err
	}
	if err := syncthing.WriteConfigXML(paths, cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

// InitNode initializes an ordinary node (can be used offline before joining a Hub).
func InitNode(paths config.Paths, opts InitOptions) (*config.Config, error) {
	if config.Exists(paths) {
		return nil, fmt.Errorf("memoryhub is already initialized at %s", paths.Home)
	}
	if err := store.EnsureBaseDirs(paths); err != nil {
		return nil, err
	}

	name := strings.TrimSpace(opts.Name)
	if name == "" {
		if h, err := os.Hostname(); err == nil && h != "" {
			name = h
		} else {
			name = "node"
		}
	}

	pub, _, err := crypto.EnsureKeyPair(paths.KeysDir())
	if err != nil {
		return nil, err
	}
	stID, err := resolveSyncthingID(paths.SyncthingDir(), opts.SyncthingIDOverride)
	if err != nil {
		return nil, err
	}
	port, err := syncthing.AllocateLocalPort()
	if err != nil {
		return nil, fmt.Errorf("allocate local gui port: %w", err)
	}
	apiKey, err := crypto.RandomHex(16)
	if err != nil {
		return nil, err
	}
	nodeID, err := crypto.RandomHex(8)
	if err != nil {
		return nil, err
	}

	listenAddr := strings.TrimSpace(opts.ListenAddr)
	if listenAddr == "" {
		listenAddr = "default"
	}

	cfg := &config.Config{
		Version: 1,
		Identity: config.Identity{
			ID:          "node_" + nodeID,
			Name:        name,
			Role:        config.RoleNode,
			PublicKey:   crypto.EncodePublicKey(pub),
			SyncthingID: stID,
			ListenAddr:  listenAddr,
			CreatedAt:   time.Now().UTC(),
		},
		Syncthing: config.SyncthingConfig{
			GUIAddr:    fmt.Sprintf("127.0.0.1:%d", port),
			APIKey:     apiKey,
			ListenAddr: listenAddr,
		},
		RemoteAccess: config.RemoteAccessConfig{
			Enabled: false,
		},
	}

	if err := config.Save(paths, cfg); err != nil {
		return nil, err
	}
	if err := syncthing.WriteConfigXML(paths, cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

// CreateInvite issues a signed offline invite token from the Hub for a new node.
func CreateInvite(paths config.Paths, nodeName string, hubAddresses []string, ttl time.Duration) (string, *crypto.InvitePayload, error) {
	cfg, err := config.Load(paths)
	if err != nil {
		return "", nil, err
	}
	if !cfg.IsHub() {
		return "", nil, errors.New("only a Hub can create invites")
	}
	nodeName = strings.TrimSpace(nodeName)
	if nodeName == "" {
		return "", nil, errors.New("node name is required")
	}
	if ttl <= 0 {
		ttl = 72 * time.Hour
	}

	priv, err := crypto.LoadPrivateKey(paths.KeysDir())
	if err != nil {
		return "", nil, err
	}
	inviteID, err := crypto.RandomHex(8)
	if err != nil {
		return "", nil, err
	}
	now := time.Now().UTC()
	payload := crypto.InvitePayload{
		NetworkID:      cfg.Identity.NetworkID,
		InviteID:       "inv_" + inviteID,
		NodeName:       nodeName,
		HubNodeID:      cfg.Identity.ID,
		HubPublicKey:   cfg.Identity.PublicKey,
		HubSyncthingID: cfg.Identity.SyncthingID,
		HubAddresses:   hubAddresses,
		IssuedAt:       now,
		ExpiresAt:      now.Add(ttl),
	}

	token, err := crypto.SignInvite(payload, priv)
	if err != nil {
		return "", nil, err
	}

	cfg.Invites = append(cfg.Invites, config.PendingInvite{
		InviteID:  payload.InviteID,
		NodeName:  nodeName,
		IssuedAt:  payload.IssuedAt,
		ExpiresAt: payload.ExpiresAt,
		Used:      false,
	})
	if err := config.Save(paths, cfg); err != nil {
		return "", nil, err
	}
	return token, &payload, nil
}

// Join verifies a Hub invite, initializes the node if needed, mounts default read-only Shared,
// and returns a signed receipt for Hub registration.
func Join(paths config.Paths, inviteToken string, opts InitOptions) (string, *crypto.ReceiptPayload, error) {
	inv, err := crypto.VerifyInvite(inviteToken, time.Now().UTC())
	if err != nil {
		return "", nil, fmt.Errorf("verify invite: %w", err)
	}

	var cfg *config.Config
	if !config.Exists(paths) {
		if strings.TrimSpace(opts.Name) == "" {
			opts.Name = inv.NodeName
		}
		cfg, err = InitNode(paths, opts)
		if err != nil {
			return "", nil, err
		}
	} else {
		cfg, err = config.Load(paths)
		if err != nil {
			return "", nil, err
		}
		if !cfg.IsNode() {
			return "", nil, errors.New("cannot join a Hub as a node")
		}
		if cfg.Hub != nil && cfg.Hub.ID != inv.HubNodeID {
			return "", nil, fmt.Errorf("node is already joined to hub %s", cfg.Hub.ID)
		}
	}

	cfg.Identity.NetworkID = inv.NetworkID
	cfg.Hub = &config.Peer{
		ID:           inv.HubNodeID,
		Name:         "hub",
		PublicKey:    inv.HubPublicKey,
		SyncthingID:  inv.HubSyncthingID,
		Addresses:    inv.HubAddresses,
		RegisteredAt: time.Now().UTC(),
	}

	// Prepare Shared read-only replica and mount ~/.memoryhub/shared if not already mounted.
	if err := os.MkdirAll(paths.SyncSharedDir(), 0o755); err != nil {
		return "", nil, err
	}
	if _, err := store.RefreshReadOnlyReplica(
		paths.SyncSharedDir(),
		paths.ReplicaSharedLink(),
		paths.ReplicaSnapshotsDir(),
		"shared",
	); err != nil {
		return "", nil, fmt.Errorf("init shared replica: %w", err)
	}
	if !hasMountKind(cfg, config.TargetKindShared, "") {
		if _, statErr := os.Lstat(paths.DefaultSharedMount()); errors.Is(statErr, os.ErrNotExist) {
			mPath, err := store.Mount(paths.DefaultSharedMount(), paths.ReplicaSharedLink())
			if err != nil {
				return "", nil, fmt.Errorf("mount default shared dir: %w", err)
			}
			cfg.Mounts = append(cfg.Mounts, config.Mount{
				Path:       mPath,
				TargetKind: config.TargetKindShared,
				Mode:       config.ModeRO,
			})
		}
	}

	if err := config.Save(paths, cfg); err != nil {
		return "", nil, err
	}
	if err := applySyncConfig(paths, cfg); err != nil {
		return "", nil, err
	}

	return CreateReceipt(paths, inv.InviteID)
}

// CreateReceipt produces a signed receipt listing this node's identity and local spaces.
// Used during initial join and whenever newly created local spaces need Hub registration.
func CreateReceipt(paths config.Paths, inviteID string) (string, *crypto.ReceiptPayload, error) {
	cfg, err := config.Load(paths)
	if err != nil {
		return "", nil, err
	}
	if !cfg.IsNode() {
		return "", nil, errors.New("only an ordinary node can create receipts")
	}
	priv, err := crypto.LoadPrivateKey(paths.KeysDir())
	if err != nil {
		return "", nil, err
	}

	var spaceIDs []string
	for _, sp := range cfg.Spaces {
		if sp.OwnerNodeID == cfg.Identity.ID {
			spaceIDs = append(spaceIDs, sp.ID)
		}
	}

	payload := crypto.ReceiptPayload{
		NetworkID:       cfg.Identity.NetworkID,
		InviteID:        inviteID,
		NodeID:          cfg.Identity.ID,
		NodeName:        cfg.Identity.Name,
		NodePublicKey:   cfg.Identity.PublicKey,
		NodeSyncthingID: cfg.Identity.SyncthingID,
		Spaces:          spaceIDs,
		IssuedAt:        time.Now().UTC(),
	}
	token, err := crypto.SignReceipt(payload, priv)
	if err != nil {
		return "", nil, err
	}
	return token, &payload, nil
}

// RegisterNode verifies a node's signed receipt on the Hub, checks for ID/space conflicts,
// registers the node and its spaces, and mounts each space's read-only replica at ~/.memoryhub/spaces/<id>.
func RegisterNode(paths config.Paths, receiptToken string) (*crypto.ReceiptPayload, []string, error) {
	cfg, err := config.Load(paths)
	if err != nil {
		return nil, nil, err
	}
	if !cfg.IsHub() {
		return nil, nil, errors.New("only a Hub can register nodes")
	}

	rcpt, err := crypto.VerifyReceipt(receiptToken)
	if err != nil {
		return nil, nil, fmt.Errorf("verify receipt: %w", err)
	}
	if rcpt.NetworkID != cfg.Identity.NetworkID {
		return nil, nil, fmt.Errorf("receipt network_id %q does not match hub network_id %q", rcpt.NetworkID, cfg.Identity.NetworkID)
	}
	if rcpt.NodeID == cfg.Identity.ID || rcpt.NodeSyncthingID == cfg.Identity.SyncthingID {
		return nil, nil, errors.New("receipt identity conflicts with Hub identity")
	}

	existingPeer := cfg.FindPeer(rcpt.NodeID)
	if existingPeer != nil {
		// Re-registration (e.g. registering new spaces from an already-trusted node) must match key & Syncthing ID.
		if existingPeer.PublicKey != rcpt.NodePublicKey || existingPeer.SyncthingID != rcpt.NodeSyncthingID {
			return nil, nil, fmt.Errorf("node ID %q already registered with a different key/device; takeover rejected", rcpt.NodeID)
		}
	} else {
		// Brand-new node must present a valid, unused invite.
		inv := cfg.FindInvite(rcpt.InviteID)
		if inv == nil {
			return nil, nil, fmt.Errorf("unknown invite ID %q", rcpt.InviteID)
		}
		if inv.Used {
			return nil, nil, fmt.Errorf("invite %q has already been used", rcpt.InviteID)
		}
		if !inv.ExpiresAt.IsZero() && time.Now().UTC().After(inv.ExpiresAt) {
			return nil, nil, fmt.Errorf("invite %q has expired", rcpt.InviteID)
		}
		for _, p := range cfg.Peers {
			if p.SyncthingID == rcpt.NodeSyncthingID || p.PublicKey == rcpt.NodePublicKey {
				return nil, nil, fmt.Errorf("device/key conflict with existing node %q; takeover rejected", p.ID)
			}
		}
		inv.Used = true
		cfg.Peers = append(cfg.Peers, config.Peer{
			ID:           rcpt.NodeID,
			Name:         rcpt.NodeName,
			PublicKey:    rcpt.NodePublicKey,
			SyncthingID:  rcpt.NodeSyncthingID,
			RegisteredAt: time.Now().UTC(),
		})
	}

	// Validate all spaces before mutating state so conflicts fail atomically.
	var newSpaces []string
	for _, spID := range rcpt.Spaces {
		if err := config.ValidateSpaceID(spID); err != nil {
			return nil, nil, err
		}
		if existing := cfg.FindSpace(spID); existing != nil {
			if existing.OwnerNodeID != rcpt.NodeID {
				return nil, nil, fmt.Errorf("space %q is already owned by %q; takeover rejected", spID, existing.OwnerNodeID)
			}
			continue
		}
		newSpaces = append(newSpaces, spID)
	}

	for _, spID := range newSpaces {
		cfg.Spaces = append(cfg.Spaces, config.Space{
			ID:          spID,
			OwnerNodeID: rcpt.NodeID,
			FolderID:    config.SpaceFolderID(spID),
			Registered:  true,
			CreatedAt:   time.Now().UTC(),
		})
		if err := os.MkdirAll(paths.SyncSpaceDir(spID), 0o755); err != nil {
			return nil, nil, err
		}
		if _, err := store.RefreshReadOnlyReplica(
			paths.SyncSpaceDir(spID),
			paths.ReplicaSpaceLink(spID),
			paths.ReplicaSnapshotsDir(),
			"space-"+spID,
		); err != nil {
			return nil, nil, fmt.Errorf("init replica for space %s: %w", spID, err)
		}
		defaultMount := paths.DefaultSpaceMount(spID)
		if _, statErr := os.Lstat(defaultMount); errors.Is(statErr, os.ErrNotExist) {
			mPath, err := store.Mount(defaultMount, paths.ReplicaSpaceLink(spID))
			if err != nil {
				return nil, nil, fmt.Errorf("mount space %s on hub: %w", spID, err)
			}
			cfg.Mounts = append(cfg.Mounts, config.Mount{
				Path:       mPath,
				TargetKind: config.TargetKindSpace,
				SpaceID:    spID,
				Mode:       config.ModeRO,
			})
		}
	}

	if err := config.Save(paths, cfg); err != nil {
		return nil, nil, err
	}
	if err := applySyncConfig(paths, cfg); err != nil {
		return nil, nil, err
	}
	return rcpt, newSpaces, nil
}

// CreateSpace creates a new local Knowledge Space owned by this node and mounts it
// (defaulting to ~/.memoryhub/spaces/<space-id> if customMount is empty).
func CreateSpace(paths config.Paths, spaceID string, customMount string) (*config.Space, string, error) {
	if err := config.ValidateSpaceID(spaceID); err != nil {
		return nil, "", err
	}
	cfg, err := config.Load(paths)
	if err != nil {
		return nil, "", err
	}
	if cfg.FindSpace(spaceID) != nil {
		return nil, "", fmt.Errorf("space %q already exists", spaceID)
	}

	storeDir := paths.StoreSpaceDir(spaceID)
	if err := os.MkdirAll(storeDir, 0o755); err != nil {
		return nil, "", fmt.Errorf("create space store: %w", err)
	}

	mountPath := strings.TrimSpace(customMount)
	if mountPath == "" {
		if err := os.MkdirAll(paths.DefaultSpacesDir(), 0o755); err != nil {
			return nil, "", err
		}
		mountPath = paths.DefaultSpaceMount(spaceID)
	}

	absMount, err := store.Mount(mountPath, storeDir)
	if err != nil {
		return nil, "", err
	}

	sp := config.Space{
		ID:          spaceID,
		OwnerNodeID: cfg.Identity.ID,
		FolderID:    config.SpaceFolderID(spaceID),
		Registered:  cfg.IsHub(),
		CreatedAt:   time.Now().UTC(),
	}
	cfg.Spaces = append(cfg.Spaces, sp)
	cfg.Mounts = append(cfg.Mounts, config.Mount{
		Path:       absMount,
		TargetKind: config.TargetKindSpace,
		SpaceID:    spaceID,
		Mode:       config.ModeRW,
	})

	if err := config.Save(paths, cfg); err != nil {
		return nil, "", err
	}
	if err := applySyncConfig(paths, cfg); err != nil {
		return nil, "", err
	}
	return &sp, absMount, nil
}

// MountSpace creates an additional local mount entry for an existing space.
func MountSpace(paths config.Paths, spaceID, mountPath string) (string, string, error) {
	cfg, err := config.Load(paths)
	if err != nil {
		return "", "", err
	}
	sp := cfg.FindSpace(spaceID)
	if sp == nil {
		return "", "", fmt.Errorf("unknown space %q", spaceID)
	}

	var target, mode string
	if sp.OwnerNodeID == cfg.Identity.ID {
		target = paths.StoreSpaceDir(spaceID)
		mode = config.ModeRW
	} else {
		if _, err := store.RefreshReadOnlyReplica(
			paths.SyncSpaceDir(spaceID),
			paths.ReplicaSpaceLink(spaceID),
			paths.ReplicaSnapshotsDir(),
			"space-"+spaceID,
		); err != nil {
			return "", "", err
		}
		target = paths.ReplicaSpaceLink(spaceID)
		mode = config.ModeRO
	}

	absMount, err := store.Mount(mountPath, target)
	if err != nil {
		return "", "", err
	}
	cfg.Mounts = append(cfg.Mounts, config.Mount{
		Path:       absMount,
		TargetKind: config.TargetKindSpace,
		SpaceID:    spaceID,
		Mode:       mode,
	})
	if err := config.Save(paths, cfg); err != nil {
		return "", "", err
	}
	return absMount, mode, nil
}

// MountShared creates an additional local mount entry for Shared.
func MountShared(paths config.Paths, mountPath string, writable bool) (string, string, error) {
	cfg, err := config.Load(paths)
	if err != nil {
		return "", "", err
	}
	if writable && !cfg.IsHub() {
		return "", "", errors.New("Shared is read-only on ordinary nodes; --writable is only allowed on Hub")
	}

	var target, mode string
	if cfg.IsHub() && writable {
		target = paths.StoreSharedDir()
		mode = config.ModeRW
	} else {
		srcDir := paths.SyncSharedDir()
		if cfg.IsHub() {
			srcDir = paths.StoreSharedDir()
		}
		if _, err := store.RefreshReadOnlyReplica(
			srcDir,
			paths.ReplicaSharedLink(),
			paths.ReplicaSnapshotsDir(),
			"shared",
		); err != nil {
			return "", "", err
		}
		target = paths.ReplicaSharedLink()
		mode = config.ModeRO
	}

	absMount, err := store.Mount(mountPath, target)
	if err != nil {
		return "", "", err
	}
	cfg.Mounts = append(cfg.Mounts, config.Mount{
		Path:       absMount,
		TargetKind: config.TargetKindShared,
		Mode:       mode,
	})
	if err := config.Save(paths, cfg); err != nil {
		return "", "", err
	}
	return absMount, mode, nil
}

// Unmount removes a local mount entry without deleting underlying data or Hub replicas.
func Unmount(paths config.Paths, mountPath string) (string, error) {
	cfg, err := config.Load(paths)
	if err != nil {
		return "", err
	}
	absMount, err := store.Unmount(mountPath)
	if err != nil {
		return "", err
	}
	filtered := cfg.Mounts[:0]
	for _, m := range cfg.Mounts {
		if filepath.Clean(m.Path) != filepath.Clean(absMount) {
			filtered = append(filtered, m)
		}
	}
	cfg.Mounts = filtered
	if err := config.Save(paths, cfg); err != nil {
		return "", err
	}
	return absMount, nil
}

type StatusReport struct {
	Home             string
	Role             string
	NodeID           string
	NodeName         string
	NetworkID        string
	DaemonRunning    bool
	DaemonPID        int
	SyncthingHealthy bool
	Hub              *config.Peer
	Peers            []config.Peer
	PeerConnected    map[string]bool
	PeerAddress      map[string]string
	Spaces           []config.Space
	Mounts           []config.Mount
	RemoteEnabled    bool
}

func Status(paths config.Paths) (*StatusReport, error) {
	cfg, err := config.Load(paths)
	if err != nil {
		return nil, err
	}
	pid, running := daemon.RunningPID(paths)
	stHealthy := false
	peerConn := make(map[string]bool)
	peerAddr := make(map[string]string)
	if cfg.Syncthing.GUIAddr != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		defer cancel()
		client := syncthing.NewClient(cfg.Syncthing)
		if err := client.Ping(ctx); err == nil {
			stHealthy = true
			if conns, err := client.Connections(ctx); err == nil {
				if cfg.Hub != nil {
					if c, ok := conns.Connections[cfg.Hub.SyncthingID]; ok {
						peerConn[cfg.Hub.ID] = c.Connected
						peerAddr[cfg.Hub.ID] = c.Address
					}
				}
				for _, p := range cfg.Peers {
					if c, ok := conns.Connections[p.SyncthingID]; ok {
						peerConn[p.ID] = c.Connected
						peerAddr[p.ID] = c.Address
					}
				}
			}
		}
	}
	return &StatusReport{
		Home:             paths.Home,
		Role:             cfg.Identity.Role,
		NodeID:           cfg.Identity.ID,
		NodeName:         cfg.Identity.Name,
		NetworkID:        cfg.Identity.NetworkID,
		DaemonRunning:    running,
		DaemonPID:        pid,
		SyncthingHealthy: stHealthy,
		Hub:              cfg.Hub,
		Peers:            cfg.Peers,
		PeerConnected:    peerConn,
		PeerAddress:      peerAddr,
		Spaces:           cfg.Spaces,
		Mounts:           cfg.Mounts,
		RemoteEnabled:    cfg.RemoteAccess.Enabled,
	}, nil
}

func resolveSyncthingID(stDir, override string) (string, error) {
	if strings.TrimSpace(override) != "" {
		return strings.TrimSpace(override), nil
	}
	return syncthing.EnsureIdentity(stDir)
}

func hasMountKind(cfg *config.Config, kind, spaceID string) bool {
	for _, m := range cfg.Mounts {
		if m.TargetKind == kind && m.SpaceID == spaceID {
			return true
		}
	}
	return false
}

func applySyncConfig(paths config.Paths, cfg *config.Config) error {
	if err := syncthing.WriteConfigXML(paths, cfg); err != nil {
		return err
	}
	// If managed Syncthing is running, ask it to reload config.xml cleanly.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	client := syncthing.NewClient(cfg.Syncthing)
	if err := client.Ping(ctx); err == nil {
		_ = client.Restart(ctx)
	}
	return nil
}
