package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"memoryhub/internal/config"
	"memoryhub/internal/daemon"
	"memoryhub/internal/network"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		printUsage()
		return nil
	}

	home, err := config.ResolveHome()
	if err != nil {
		return err
	}
	paths := config.NewPaths(home)

	switch args[0] {
	case "-h", "--help", "help":
		printUsage()
		return nil
	case "init":
		return cmdInit(paths, args[1:])
	case "invite":
		return cmdInvite(paths, args[1:])
	case "join":
		return cmdJoin(paths, args[1:])
	case "receipt":
		return cmdReceipt(paths, args[1:])
	case "node":
		return cmdNode(paths, args[1:])
	case "space":
		return cmdSpace(paths, args[1:])
	case "shared":
		return cmdShared(paths, args[1:])
	case "unmount":
		return cmdUnmount(paths, args[1:])
	case "daemon":
		return cmdDaemon(paths, args[1:])
	case "status":
		return cmdStatus(paths)
	default:
		return fmt.Errorf("unknown command %q (run 'memoryhub help')", args[0])
	}
}

func printUsage() {
	fmt.Print(`memoryhub - personal multi-machine knowledge transport

Usage:
  memoryhub init hub [--name <name>] [--addr <tcp://0.0.0.0:22000>]
  memoryhub init node [--name <name>]

  memoryhub invite create <node-name> [--addr <tcp://host:port>] [--ttl 72h] [--out <file>]
  memoryhub join <invite-token-or-file> [--name <name>] [--out <receipt-file>]
  memoryhub receipt [--out <receipt-file>]
  memoryhub node register <receipt-token-or-file>

  memoryhub space create <space-id> [--mount <path>]
  memoryhub space list
  memoryhub space mount <space-id> <path>
  memoryhub shared mount <path> [--writable]
  memoryhub unmount <path>

  memoryhub daemon install|uninstall|start|stop|status|run
  memoryhub status

Environment:
  MEMORYHUB_HOME           Override home directory (default: ~/.memoryhub)
  MEMORYHUB_SYNCTHING_BIN  Override syncthing binary path
`)
}

func cmdInit(paths config.Paths, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: memoryhub init <hub|node> [flags]")
	}
	role := args[0]
	fs := flag.NewFlagSet("init "+role, flag.ContinueOnError)
	name := fs.String("name", "", "node display name")
	addr := fs.String("addr", "", "syncthing listen address (e.g. tcp://0.0.0.0:22000)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}

	opts := network.InitOptions{
		Name:       *name,
		ListenAddr: *addr,
	}

	switch role {
	case config.RoleHub:
		cfg, err := network.InitHub(paths, opts)
		if err != nil {
			return err
		}
		fmt.Printf("Initialized Hub %q (%s)\n", cfg.Identity.Name, cfg.Identity.ID)
		fmt.Printf("  Network: %s\n", cfg.Identity.NetworkID)
		fmt.Printf("  Shared:  %s (writable)\n", paths.DefaultSharedMount())
		fmt.Printf("  Next:    memoryhub daemon install\n")
		return nil
	case config.RoleNode:
		cfg, err := network.InitNode(paths, opts)
		if err != nil {
			return err
		}
		fmt.Printf("Initialized Node %q (%s)\n", cfg.Identity.Name, cfg.Identity.ID)
		fmt.Printf("  Spaces:  %s\n", paths.DefaultSpacesDir())
		fmt.Printf("  Next:    memoryhub space create <id>  or  memoryhub join <invite>\n")
		return nil
	default:
		return fmt.Errorf("unknown role %q (expected 'hub' or 'node')", role)
	}
}

func cmdInvite(paths config.Paths, args []string) error {
	if len(args) < 2 || args[0] != "create" {
		return errors.New("usage: memoryhub invite create <node-name> [--addr <tcp://host:port>] [--ttl 72h] [--out <file>]")
	}
	nodeName := args[1]
	fs := flag.NewFlagSet("invite create", flag.ContinueOnError)
	addr := fs.String("addr", "", "comma-separated Hub Syncthing addresses (e.g. tcp://1.2.3.4:22000)")
	ttl := fs.Duration("ttl", 72*time.Hour, "invite validity duration")
	outFile := fs.String("out", "", "write invite token to file")
	if err := fs.Parse(args[2:]); err != nil {
		return err
	}

	var addrs []string
	if strings.TrimSpace(*addr) != "" {
		for _, a := range strings.Split(*addr, ",") {
			if s := strings.TrimSpace(a); s != "" {
				addrs = append(addrs, s)
			}
		}
	}

	token, payload, err := network.CreateInvite(paths, nodeName, addrs, *ttl)
	if err != nil {
		return err
	}
	if *outFile != "" {
		if err := os.WriteFile(*outFile, []byte(token+"\n"), 0o600); err != nil {
			return fmt.Errorf("write invite file: %w", err)
		}
		fmt.Printf("Invite %s written to %s (expires %s)\n", payload.InviteID, *outFile, payload.ExpiresAt.Format(time.RFC3339))
		return nil
	}
	fmt.Println(token)
	return nil
}

func cmdJoin(paths config.Paths, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: memoryhub join <invite-token-or-file> [--name <name>] [--out <receipt-file>]")
	}
	input := args[0]
	fs := flag.NewFlagSet("join", flag.ContinueOnError)
	name := fs.String("name", "", "override node display name")
	outFile := fs.String("out", "", "write receipt token to file")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}

	token, err := readTokenOrFile(input)
	if err != nil {
		return err
	}
	receipt, payload, err := network.Join(paths, token, network.InitOptions{Name: *name})
	if err != nil {
		return err
	}
	if *outFile != "" {
		if err := os.WriteFile(*outFile, []byte(receipt+"\n"), 0o600); err != nil {
			return fmt.Errorf("write receipt file: %w", err)
		}
		fmt.Printf("Joined network %s as %q (%s)\n", payload.NetworkID, payload.NodeName, payload.NodeID)
		fmt.Printf("  Shared:  %s (read-only)\n", paths.DefaultSharedMount())
		fmt.Printf("  Receipt: %s\n", *outFile)
		return nil
	}
	fmt.Printf("Joined network %s as %q (%s)\n", payload.NetworkID, payload.NodeName, payload.NodeID)
	fmt.Printf("Shared mounted at: %s (read-only)\n", paths.DefaultSharedMount())
	fmt.Printf("Receipt (run 'memoryhub node register <receipt>' on Hub):\n%s\n", receipt)
	return nil
}

func cmdReceipt(paths config.Paths, args []string) error {
	fs := flag.NewFlagSet("receipt", flag.ContinueOnError)
	outFile := fs.String("out", "", "write receipt token to file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	token, _, err := network.CreateReceipt(paths, "")
	if err != nil {
		return err
	}
	if *outFile != "" {
		if err := os.WriteFile(*outFile, []byte(token+"\n"), 0o600); err != nil {
			return err
		}
		fmt.Printf("Receipt written to %s\n", *outFile)
		return nil
	}
	fmt.Println(token)
	return nil
}

func cmdNode(paths config.Paths, args []string) error {
	if len(args) < 2 || args[0] != "register" {
		return errors.New("usage: memoryhub node register <receipt-token-or-file>")
	}
	token, err := readTokenOrFile(args[1])
	if err != nil {
		return err
	}
	rcpt, newSpaces, err := network.RegisterNode(paths, token)
	if err != nil {
		return err
	}
	fmt.Printf("Registered node %q (%s)\n", rcpt.NodeName, rcpt.NodeID)
	if len(newSpaces) > 0 {
		fmt.Printf("Registered spaces (read-only replicas mounted under %s): %s\n",
			paths.DefaultSpacesDir(), strings.Join(newSpaces, ", "))
	}
	return nil
}

func cmdSpace(paths config.Paths, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: memoryhub space <create|list|mount> ...")
	}
	switch args[0] {
	case "create":
		if len(args) < 2 {
			return errors.New("usage: memoryhub space create <space-id> [--mount <path>]")
		}
		spaceID := args[1]
		fs := flag.NewFlagSet("space create", flag.ContinueOnError)
		mountPath := fs.String("mount", "", "custom mount path (default: ~/.memoryhub/spaces/<space-id>)")
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		sp, mounted, err := network.CreateSpace(paths, spaceID, *mountPath)
		if err != nil {
			return err
		}
		fmt.Printf("Created space %q -> %s (rw)\n", sp.ID, mounted)
		return nil
	case "list":
		cfg, err := config.Load(paths)
		if err != nil {
			return err
		}
		if len(cfg.Spaces) == 0 {
			fmt.Println("No spaces configured.")
			return nil
		}
		for _, sp := range cfg.Spaces {
			role := "ro-replica"
			if sp.OwnerNodeID == cfg.Identity.ID {
				role = "owner-rw"
			}
			fmt.Printf("%-24s owner=%-16s mode=%s\n", sp.ID, sp.OwnerNodeID, role)
		}
		return nil
	case "mount":
		if len(args) < 3 {
			return errors.New("usage: memoryhub space mount <space-id> <path>")
		}
		mounted, mode, err := network.MountSpace(paths, args[1], args[2])
		if err != nil {
			return err
		}
		fmt.Printf("Mounted space %q -> %s (%s)\n", args[1], mounted, mode)
		return nil
	default:
		return fmt.Errorf("unknown space subcommand %q", args[0])
	}
}

func cmdShared(paths config.Paths, args []string) error {
	if len(args) < 2 || args[0] != "mount" {
		return errors.New("usage: memoryhub shared mount <path> [--writable]")
	}
	mountPath := args[1]
	fs := flag.NewFlagSet("shared mount", flag.ContinueOnError)
	writable := fs.Bool("writable", false, "mount Shared as writable (Hub only)")
	if err := fs.Parse(args[2:]); err != nil {
		return err
	}
	mounted, mode, err := network.MountShared(paths, mountPath, *writable)
	if err != nil {
		return err
	}
	fmt.Printf("Mounted Shared -> %s (%s)\n", mounted, mode)
	return nil
}

func cmdUnmount(paths config.Paths, args []string) error {
	if len(args) < 1 {
		return errors.New("usage: memoryhub unmount <path>")
	}
	unmounted, err := network.Unmount(paths, args[0])
	if err != nil {
		return err
	}
	fmt.Printf("Unmounted %s (underlying data preserved)\n", unmounted)
	return nil
}

func cmdDaemon(paths config.Paths, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: memoryhub daemon <install|uninstall|start|stop|status|run>")
	}
	switch args[0] {
	case "install":
		res, err := daemon.InstallService(paths)
		if err != nil {
			return err
		}
		fmt.Printf("Installed auto-start service (%s): %s\n", res.Manager, res.ServiceFile)
		if res.Warning != "" {
			fmt.Printf("Warning: %s\n", res.Warning)
		} else if res.Started {
			fmt.Println("Service is enabled on boot and running now.")
		}
		return nil
	case "uninstall":
		removed, err := daemon.UninstallService()
		if err != nil {
			return err
		}
		fmt.Printf("Removed auto-start service: %s\n", removed)
		return nil
	case "run":
		return daemon.RunForeground(context.Background(), paths, os.Stdout)
	case "start":
		pid, err := daemon.StartBackground(paths)
		if err != nil {
			return err
		}
		fmt.Printf("memoryhub daemon started (pid %d, log: %s)\n", pid, paths.DaemonLogPath())
		return nil
	case "stop":
		stopped, err := daemon.StopBackground(paths)
		if err != nil {
			return err
		}
		if !stopped {
			fmt.Println("memoryhub daemon is not running")
			return nil
		}
		fmt.Println("memoryhub daemon stopped")
		return nil
	case "status":
		pid, running := daemon.RunningPID(paths)
		if !running {
			fmt.Println("daemon: stopped")
			return nil
		}
		fmt.Printf("daemon: running (pid %d)\n", pid)
		return nil
	default:
		return fmt.Errorf("unknown daemon subcommand %q", args[0])
	}
}

func cmdStatus(paths config.Paths) error {
	st, err := network.Status(paths)
	if err != nil {
		return err
	}
	fmt.Printf("Role:      %s\n", st.Role)
	fmt.Printf("Node:      %s (%s)\n", st.NodeName, st.NodeID)
	if st.NetworkID != "" {
		fmt.Printf("Network:   %s\n", st.NetworkID)
	}
	fmt.Printf("Home:      %s\n", st.Home)
	if st.DaemonRunning {
		fmt.Printf("Daemon:    running (pid %d)\n", st.DaemonPID)
	} else {
		fmt.Printf("Daemon:    stopped\n")
	}
	fmt.Printf("Syncthing: healthy=%v\n", st.SyncthingHealthy)
	fmt.Printf("Remote:    enabled=%v (v1 default off)\n", st.RemoteEnabled)
	if st.Hub != nil {
		connState := "unknown"
		if st.SyncthingHealthy {
			if st.PeerConnected[st.Hub.ID] {
				connState = "connected"
			} else {
				connState = "disconnected (check Hub TCP 22000 firewall)"
			}
		}
		fmt.Printf("Hub:       %s (%s) [%s]\n", st.Hub.ID, strings.Join(st.Hub.Addresses, ", "), connState)
	}
	if len(st.Peers) > 0 {
		fmt.Printf("Peers (%d):\n", len(st.Peers))
		for _, p := range st.Peers {
			if st.SyncthingHealthy {
				state := "disconnected"
				if st.PeerConnected[p.ID] {
					state = "connected"
				}
				fmt.Printf("  - %s (%s) [%s]\n", p.Name, p.ID, state)
			} else {
				fmt.Printf("  - %s (%s)\n", p.Name, p.ID)
			}
		}
	}
	if len(st.Spaces) > 0 {
		fmt.Printf("Spaces (%d):\n", len(st.Spaces))
		for _, sp := range st.Spaces {
			fmt.Printf("  - %s (owner=%s)\n", sp.ID, sp.OwnerNodeID)
		}
	}
	if len(st.Mounts) > 0 {
		fmt.Printf("Mounts (%d):\n", len(st.Mounts))
		for _, m := range st.Mounts {
			label := m.TargetKind
			if m.SpaceID != "" {
				label += ":" + m.SpaceID
			}
			fmt.Printf("  - %s -> %s [%s]\n", m.Path, label, m.Mode)
		}
	}
	return nil
}

func readTokenOrFile(input string) (string, error) {
	s := strings.TrimSpace(input)
	if s == "" {
		return "", errors.New("empty token or file path")
	}
	if info, err := os.Stat(s); err == nil && !info.IsDir() {
		b, err := os.ReadFile(s)
		if err != nil {
			return "", fmt.Errorf("read file %s: %w", s, err)
		}
		return strings.TrimSpace(string(b)), nil
	}
	return s, nil
}
