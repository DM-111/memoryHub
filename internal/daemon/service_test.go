package daemon

import (
	"strings"
	"testing"
)

func TestRenderLaunchdPlist(t *testing.T) {
	out, err := RenderLaunchdPlist(ServiceSpec{
		ExePath: "/Users/alice/.local/bin/memoryhub",
		Home:    "/Users/alice/.memoryhub",
		LogPath: "/Users/alice/.memoryhub/.internal/daemon.log",
	})
	if err != nil {
		t.Fatalf("RenderLaunchdPlist: %v", err)
	}
	s := string(out)
	for _, want := range []string{
		launchdLabel,
		"/Users/alice/.local/bin/memoryhub",
		"<string>daemon</string>",
		"<string>run</string>",
		"/Users/alice/.memoryhub",
		"<key>KeepAlive</key>",
		"<key>RunAtLoad</key>",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("plist missing %q:\n%s", want, s)
		}
	}
}

func TestRenderSystemdUnit(t *testing.T) {
	// Root (system-level) unit for Lighthouse.
	sysOut, err := RenderSystemdUnit(ServiceSpec{
		ExePath: "/usr/local/bin/memoryhub",
		Home:    "/root/.memoryhub",
		LogPath: "/root/.memoryhub/.internal/daemon.log",
		User:    "",
	})
	if err != nil {
		t.Fatalf("RenderSystemdUnit system: %v", err)
	}
	if !strings.Contains(string(sysOut), "WantedBy=multi-user.target") {
		t.Fatalf("expected multi-user.target in system unit:\n%s", string(sysOut))
	}
	if !strings.Contains(string(sysOut), "ExecStart=/usr/local/bin/memoryhub daemon run") {
		t.Fatalf("missing ExecStart in system unit:\n%s", string(sysOut))
	}

	// Non-root user-level unit.
	usrOut, err := RenderSystemdUnit(ServiceSpec{
		ExePath: "/home/ubuntu/.local/bin/memoryhub",
		Home:    "/home/ubuntu/.memoryhub",
		LogPath: "/home/ubuntu/.memoryhub/.internal/daemon.log",
		User:    "user",
	})
	if err != nil {
		t.Fatalf("RenderSystemdUnit user: %v", err)
	}
	if !strings.Contains(string(usrOut), "WantedBy=default.target") {
		t.Fatalf("expected default.target in user unit:\n%s", string(usrOut))
	}
}
