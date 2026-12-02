package syncthing

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"testing"

	"memoryhub/internal/config"
)

func TestFindBinaryManagedHome(t *testing.T) {
	home := filepath.Join(t.TempDir(), "mhub-home")
	t.Setenv("MEMORYHUB_HOME", home)
	t.Setenv("MEMORYHUB_SYNCTHING_BIN", "")

	managedDir := filepath.Join(home, ".internal", "bin")
	if err := os.MkdirAll(managedDir, 0o755); err != nil {
		t.Fatalf("mkdir managed bin: %v", err)
	}
	managedBin := filepath.Join(managedDir, "syncthing")
	if err := os.WriteFile(managedBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write fake managed syncthing: %v", err)
	}

	got, err := FindBinary()
	if err != nil {
		t.Fatalf("FindBinary: %v", err)
	}
	if got != managedBin {
		t.Fatalf("expected managed syncthing %q, got %q", managedBin, got)
	}
}

func TestRenderConfigXMLDirections(t *testing.T) {
	tmp := t.TempDir()

	// Hub config: Shared is sendonly to all peers; peer spaces are receiveonly from owner only.
	hubPaths := config.NewPaths(filepath.Join(tmp, "hub"))
	hubCfg := &config.Config{
		Version: 1,
		Identity: config.Identity{
			ID:          "hub_1",
			Name:        "lighthouse",
			Role:        config.RoleHub,
			SyncthingID: "ST-HUB",
		},
		Peers: []config.Peer{
			{ID: "node_a", Name: "mac-a", SyncthingID: "ST-A"},
			{ID: "node_b", Name: "mac-b", SyncthingID: "ST-B"},
		},
		Spaces: []config.Space{
			{ID: "work", OwnerNodeID: "node_a", FolderID: config.SpaceFolderID("work")},
		},
		Syncthing: config.SyncthingConfig{
			GUIAddr:    "127.0.0.1:18384",
			APIKey:     "secret",
			ListenAddr: "tcp://0.0.0.0:22000",
		},
	}

	hubXML, err := RenderConfigXML(hubPaths, hubCfg)
	if err != nil {
		t.Fatalf("RenderConfigXML hub: %v", err)
	}
	var parsedHub xmlConfig
	if err := xml.Unmarshal(hubXML, &parsedHub); err != nil {
		t.Fatalf("unmarshal hub xml: %v", err)
	}
	if len(parsedHub.Folders) != 2 {
		t.Fatalf("expected 2 folders on hub, got %d", len(parsedHub.Folders))
	}
	if parsedHub.Folders[0].ID != config.SharedFolderID || parsedHub.Folders[0].Type != FolderTypeSendOnly || len(parsedHub.Folders[0].Devices) != 3 {
		t.Fatalf("unexpected hub shared folder: %+v", parsedHub.Folders[0])
	}
	if parsedHub.Folders[1].ID != config.SpaceFolderID("work") || parsedHub.Folders[1].Type != FolderTypeReceiveOnly || len(parsedHub.Folders[1].Devices) != 2 {
		t.Fatalf("unexpected hub space folder: %+v", parsedHub.Folders[1])
	}
	if parsedHub.Folders[0].MaxConflicts != 0 || parsedHub.Folders[1].MaxConflicts != 0 {
		t.Fatalf("expected maxConflicts=0 on all folders")
	}

	// Node config: Shared is receiveonly from Hub; own space is sendonly to Hub.
	nodePaths := config.NewPaths(filepath.Join(tmp, "node-a"))
	nodeCfg := &config.Config{
		Version: 1,
		Identity: config.Identity{
			ID:          "node_a",
			Name:        "mac-a",
			Role:        config.RoleNode,
			SyncthingID: "ST-A",
		},
		Hub: &config.Peer{
			ID:          "hub_1",
			Name:        "lighthouse",
			SyncthingID: "ST-HUB",
			Addresses:   []string{"tcp://1.2.3.4:22000"},
		},
		Spaces: []config.Space{
			{ID: "work", OwnerNodeID: "node_a", FolderID: config.SpaceFolderID("work")},
		},
		Syncthing: config.SyncthingConfig{
			GUIAddr: "127.0.0.1:18385",
			APIKey:  "secret2",
		},
	}

	nodeXML, err := RenderConfigXML(nodePaths, nodeCfg)
	if err != nil {
		t.Fatalf("RenderConfigXML node: %v", err)
	}
	var parsedNode xmlConfig
	if err := xml.Unmarshal(nodeXML, &parsedNode); err != nil {
		t.Fatalf("unmarshal node xml: %v", err)
	}
	if len(parsedNode.Folders) != 2 {
		t.Fatalf("expected 2 folders on node, got %d", len(parsedNode.Folders))
	}
	if parsedNode.Folders[0].ID != config.SharedFolderID || parsedNode.Folders[0].Type != FolderTypeReceiveOnly {
		t.Fatalf("unexpected node shared folder: %+v", parsedNode.Folders[0])
	}
	if parsedNode.Folders[1].ID != config.SpaceFolderID("work") || parsedNode.Folders[1].Type != FolderTypeSendOnly {
		t.Fatalf("unexpected node space folder: %+v", parsedNode.Folders[1])
	}
}
