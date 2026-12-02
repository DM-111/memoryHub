package config

import (
	"testing"
	"time"
)

func TestValidateSpaceID(t *testing.T) {
	valid := []string{"work-notes", "space_1", "a.b-c", "01"}
	for _, id := range valid {
		if err := ValidateSpaceID(id); err != nil {
			t.Fatalf("expected valid space ID %q, got error: %v", id, err)
		}
	}

	invalid := []string{"", "shared", "Shared", "../escape", "a/b", "-leading"}
	for _, id := range invalid {
		if err := ValidateSpaceID(id); err == nil {
			t.Fatalf("expected error for invalid space ID %q", id)
		}
	}
}

func TestConfigSaveLoadAndRemoteAccessValidation(t *testing.T) {
	paths := NewPaths(t.TempDir())
	cfg := &Config{
		Version: 1,
		Identity: Identity{
			ID:        "hub_1",
			Name:      "lighthouse",
			Role:      RoleHub,
			CreatedAt: time.Now().UTC(),
		},
		Spaces: []Space{
			{ID: "work", OwnerNodeID: "node_a", FolderID: SpaceFolderID("work")},
		},
		RemoteAccess: RemoteAccessConfig{
			Enabled: false,
			Connections: []RemoteConnectionGrant{
				{
					ConnectionID:  "conn_1",
					ReadAllSpaces: true,
					WriteSpaces:   []string{TargetKindShared},
				},
			},
		},
	}

	if err := Save(paths, cfg); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	loaded, err := Load(paths)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if loaded.Identity.ID != "hub_1" || len(loaded.Spaces) != 1 {
		t.Fatalf("unexpected loaded config: %+v", loaded)
	}

	// Enabling remote access in v1 must fail.
	cfg.RemoteAccess.Enabled = true
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error when remote_access.enabled=true in v1")
	}
	cfg.RemoteAccess.Enabled = false

	// Wildcard write must fail.
	cfg.RemoteAccess.Connections[0].WriteSpaces = []string{"*"}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for wildcard write_spaces")
	}

	// Write permission on space not owned by Hub must fail.
	cfg.RemoteAccess.Connections[0].WriteSpaces = []string{"work"}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for write permission on non-Hub-owned space")
	}
}
