// Command ffmpeg-gui-quorator provides the headless quorum witness daemon and Unix-socket CLI.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/alexolivan/ffmpeg-gui-quorator/internal/config"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/control"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/engine"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/netutil"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/store"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/version"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(2)
	}

	sub := os.Args[1]
	args := os.Args[2:]
	var err error

	switch sub {
	case "serve":
		err = cmdServe(args)
	case "status":
		err = cmdStatus(args)
	case "events":
		err = cmdEvents(args)
	case "token":
		err = cmdToken(args)
	case "lease":
		err = cmdLease(args)
	case "reload":
		err = cmdReload(args)
	case "announce":
		err = cmdAnnounce(args)
	case "version", "--version", "-v":
		err = cmdVersion(args)
	case "help", "--help", "-h":
		printUsage()
		return
	default:
		fmt.Fprintf(os.Stderr, "Unknown command %q\n\n", sub)
		printUsage()
		os.Exit(2)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Print(`ffmpeg-gui-quorator - Lightweight quorum witness daemon & CLI (voter_only)

Usage:
  ffmpeg-gui-quorator <command> [flags]

Commands:
  serve                        Run the headless RPC witness daemon (systemd/Docker)
  status                       Show live daemon status, active leases, and token summary
  events                       Show recent lease transition events
  token <subcommand>           Manage FGPEER- Join Tokens (create, list, suspend, activate, revoke, delete)
  lease release <trigger_key>  Manually release an active RAM lease
  reload                       Hot-reload quorator.conf and TLS certificates
  announce                     Emit immediate UDP LAN beacon and unicast announces
  version                      Print version and build metadata
`)
}

func defaultBaseConfig() (*config.Config, string) {
	if os.Geteuid() == 0 {
		return config.DefaultSystemConfig(), config.DefaultSystemConfigPath()
	}
	return config.DefaultUserConfig(), config.DefaultUserConfigPath()
}

func resolveConfig(confPath string) (*config.Config, string, error) {
	base, defPath := defaultBaseConfig()
	if strings.TrimSpace(confPath) == "" {
		if _, err := os.Stat(defPath); err == nil {
			confPath = defPath
		} else if _, err := os.Stat(config.DefaultSystemConfigPath()); err == nil {
			confPath = config.DefaultSystemConfigPath()
			base = config.DefaultSystemConfig()
		} else {
			confPath = defPath
		}
	}
	cfg, err := config.Load(confPath, base, true)
	if err != nil {
		return nil, confPath, err
	}
	if err := config.ApplyEnv(cfg); err != nil {
		return nil, confPath, err
	}
	return cfg, confPath, nil
}

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	confPath := fs.String("config", "", "Path to quorator.conf")
	listen := fs.String("listen", "", "Override RPC bind:port (e.g. 0.0.0.0:9443)")
	tlsMode := fs.String("tls", "", "Override TLS mode (auto|custom|off)")
	tlsCert := fs.String("tls-cert", "", "Override TLS cert PEM path")
	tlsKey := fs.String("tls-key", "", "Override TLS key PEM path")
	dataDir := fs.String("data-dir", "", "Override state data directory")
	ctlSock := fs.String("control-socket", "", "Override Unix control socket path")
	name := fs.String("name", "", "Override witness name")
	logLevel := fs.String("log-level", "", "Override logging level (debug|info|warn|error)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, resolvedPath, err := resolveConfig(*confPath)
	if err != nil {
		return err
	}
	if *listen != "" {
		host, portStr, err := net.SplitHostPort(*listen)
		if err != nil {
			return fmt.Errorf("invalid --listen %q: %w", *listen, err)
		}
		p, err := strconv.Atoi(portStr)
		if err != nil {
			return fmt.Errorf("invalid --listen port %q: %w", portStr, err)
		}
		if host != "" {
			cfg.RPC.Bind = host
		}
		cfg.RPC.Port = p
	}
	if *tlsMode != "" {
		cfg.TLS.Mode = strings.ToLower(*tlsMode)
	}
	if *tlsCert != "" {
		cfg.TLS.CertFile = *tlsCert
	}
	if *tlsKey != "" {
		cfg.TLS.KeyFile = *tlsKey
	}
	if *dataDir != "" {
		cfg.Storage.DataDir = *dataDir
	}
	if *ctlSock != "" {
		cfg.Control.Socket = *ctlSock
	}
	if *name != "" {
		cfg.Witness.Name = *name
	}
	if *logLevel != "" {
		cfg.Logging.Level = strings.ToLower(*logLevel)
	}

	baseDefaults, _ := defaultBaseConfig()
	eng, err := engine.New(cfg, resolvedPath, engine.Options{
		EnableControlSocket: true,
		BaseDefaults:        baseDefaults,
	})
	if err != nil {
		return err
	}
	if err := eng.StartControlSocket(); err != nil {
		return err
	}
	if err := eng.StartRPC(); err != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = eng.Shutdown(ctx)
		cancel()
		return err
	}

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigCh)

	for sig := range sigCh {
		if sig == syscall.SIGHUP {
			if _, err := eng.ReloadFromDisk(); err != nil {
				fmt.Fprintf(os.Stderr, "SIGHUP reload failed: %v\n", err)
			}
			continue
		}
		break
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return eng.Shutdown(ctx)
}

func resolveSocket(confPath, sockFlag string) (*config.Config, string, error) {
	cfg, _, err := resolveConfig(confPath)
	if err != nil {
		return nil, "", err
	}
	sock := cfg.Control.Socket
	if strings.TrimSpace(sockFlag) != "" {
		sock = sockFlag
	}
	return cfg, sock, nil
}

func cmdStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	confPath := fs.String("config", "", "Path to quorator.conf")
	sockFlag := fs.String("socket", "", "Unix control socket path")
	asJSON := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, sock, err := resolveSocket(*confPath, *sockFlag)
	if err != nil {
		return err
	}

	st, err := control.NewClient(sock).Status(context.Background())
	if err != nil {
		return fmt.Errorf("failed querying daemon at %s: %w", sock, err)
	}
	if *asJSON {
		return printJSON(st)
	}

	fmt.Printf("Witness:  %s (%s)\n", st.Name, st.NodeID)
	fmt.Printf("Version:  %s\n", st.Version)
	fmt.Printf("RPC:      %s://%s (tls=%s, running=%t, uptime=%ds)\n", st.Scheme, st.ListenAddr, st.TLSMode, st.Running, st.UptimeSeconds)
	fmt.Printf("Beacon:   enabled=%t port=%d contenders=%d ips=%s\n", st.BeaconEnabled, st.BeaconPort, len(st.Contenders), strings.Join(st.LocalIPs, ", "))
	fmt.Printf("Data Dir: %s\n", st.DataDir)
	fmt.Printf("Tokens:   %d active / %d total\n", st.TokensActive, st.TokensTotal)
	fmt.Println()
	if len(st.Leases) == 0 {
		fmt.Println("Active Leases: none")
		return nil
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "TRIGGER\tACTIVE_NODE\tWEIGHT\tEPOCH\tTTL_REM")
	for _, l := range st.Leases {
		nodeCol := l.LeaderNodeID
		if l.LeaderAlias != "" {
			shortID := l.LeaderNodeID
			if len(shortID) > 12 {
				shortID = shortID[:8] + "…"
			}
			nodeCol = fmt.Sprintf("%s (%s)", l.LeaderAlias, shortID)
		}
		fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%.2fs / %.0fs\n", l.TriggerKey, nodeCol, l.LeaderWeight, l.Epoch, l.LeaseRemainingSeconds, l.TTLSeconds)
	}
	return tw.Flush()
}

func cmdEvents(args []string) error {
	fs := flag.NewFlagSet("events", flag.ContinueOnError)
	confPath := fs.String("config", "", "Path to quorator.conf")
	sockFlag := fs.String("socket", "", "Unix control socket path")
	limit := fs.Int("limit", 50, "Maximum events to display")
	asJSON := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, sock, err := resolveSocket(*confPath, *sockFlag)
	if err != nil {
		return err
	}

	evs, err := control.NewClient(sock).Events(context.Background(), *limit)
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(evs)
	}
	if len(evs) == 0 {
		fmt.Println("No recent lease transition events.")
		return nil
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "TIMESTAMP\tEVENT\tTRIGGER\tNODE\tEPOCH")
	for _, ev := range evs {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\n", ev.Timestamp, ev.Event, ev.TriggerKey, ev.NodeID, ev.Epoch)
	}
	return tw.Flush()
}

func cmdToken(args []string) error {
	if len(args) < 1 {
		return errors.New("usage: ffmpeg-gui-quorator token <create|list|suspend|activate|revoke|delete> [flags]")
	}
	action := args[0]
	rest := args[1:]

	switch action {
	case "create":
		fs := flag.NewFlagSet("token create", flag.ContinueOnError)
		confPath := fs.String("config", "", "Path to quorator.conf")
		sockFlag := fs.String("socket", "", "Unix control socket path")
		alias := fs.String("alias", "Cluster-Peer", "Token alias")
		endpoint := fs.String("endpoint", "", "Witness endpoint URL (auto-detected if empty)")
		offline := fs.Bool("offline", false, "Operate directly on state.json without daemon")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(rest); err != nil {
			return err
		}

		cfg, sock, err := resolveSocket(*confPath, *sockFlag)
		if err != nil {
			return err
		}
		ep := strings.TrimSpace(*endpoint)
		if ep == "" {
			suggested := netutil.SuggestedEndpoints(cfg.Scheme(), cfg.RPC.Port)
			if len(suggested) > 0 {
				ep = suggested[0]
			}
		}

		var resp control.CreateTokenResponse
		if !*offline {
			resp, err = control.NewClient(sock).CreateToken(context.Background(), *alias, ep)
		}
		if *offline || err != nil {
			if !*offline && !isSocketUnavailable(err) {
				return err
			}
			st, oerr := store.Open(cfg.Storage.DataDir)
			if oerr != nil {
				return oerr
			}
			view, joinTok, cerr := st.CreateToken(*alias, ep, cfg.Witness.Name)
			if cerr != nil {
				return cerr
			}
			resp = control.CreateTokenResponse{Token: view, JoinToken: joinTok}
			if !*offline && !*asJSON {
				fmt.Fprintln(os.Stderr, "(daemon not running: persisted directly to state.json)")
			}
		}

		if *asJSON {
			return printJSON(resp)
		}
		fmt.Printf("Token ID:   %s\n", resp.Token.TokenID)
		fmt.Printf("Alias:      %s\n", resp.Token.Alias)
		fmt.Printf("Endpoint:   %s\n", resp.Token.Endpoint)
		fmt.Printf("Join Token:\n%s\n", resp.JoinToken)
		return nil

	case "list":
		fs := flag.NewFlagSet("token list", flag.ContinueOnError)
		confPath := fs.String("config", "", "Path to quorator.conf")
		sockFlag := fs.String("socket", "", "Unix control socket path")
		offline := fs.Bool("offline", false, "Read directly from state.json")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(rest); err != nil {
			return err
		}

		cfg, sock, err := resolveSocket(*confPath, *sockFlag)
		if err != nil {
			return err
		}
		var tokens []store.TokenView
		if !*offline {
			tokens, err = control.NewClient(sock).ListTokens(context.Background())
		}
		if *offline || err != nil {
			if !*offline && !isSocketUnavailable(err) {
				return err
			}
			st, oerr := store.Open(cfg.Storage.DataDir)
			if oerr != nil {
				return oerr
			}
			tokens = st.ListTokens()
		}

		if *asJSON {
			return printJSON(tokens)
		}
		if len(tokens) == 0 {
			fmt.Println("No witness tokens registered.")
			return nil
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "TOKEN_ID\tALIAS\tSTATUS\tLAST_PEER_IP\tLAST_CANDIDATE\tLAST_USED")
		for _, tok := range tokens {
			peerCol := emptyDash(tok.LastPeerIP)
			if len(tok.SharedPeers) >= 2 {
				peerCol = fmt.Sprintf("%s [SHARED:%d]", peerCol, len(tok.SharedPeers))
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
				tok.TokenID, tok.Alias, tok.Status, peerCol, emptyDash(tok.LastCandidateID), emptyDash(tok.LastUsedAt))
		}
		return tw.Flush()

	case "suspend", "activate", "revoke", "delete":
		fs := flag.NewFlagSet("token "+action, flag.ContinueOnError)
		confPath := fs.String("config", "", "Path to quorator.conf")
		sockFlag := fs.String("socket", "", "Unix control socket path")
		offline := fs.Bool("offline", false, "Operate directly on state.json")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if fs.NArg() < 1 {
			return fmt.Errorf("missing <token_id> argument")
		}
		tokenID := fs.Arg(0)

		cfg, sock, err := resolveSocket(*confPath, *sockFlag)
		if err != nil {
			return err
		}

		if action == "delete" {
			if !*offline {
				err = control.NewClient(sock).DeleteToken(context.Background(), tokenID)
			}
			if *offline || err != nil {
				if !*offline && !isSocketUnavailable(err) {
					return err
				}
				st, oerr := store.Open(cfg.Storage.DataDir)
				if oerr != nil {
					return oerr
				}
				if derr := st.DeleteToken(tokenID); derr != nil {
					return derr
				}
			}
			if *asJSON {
				return printJSON(map[string]any{"token_id": tokenID, "deleted": true})
			}
			fmt.Printf("Deleted token %s\n", tokenID)
			return nil
		}

		targetStatus := map[string]string{
			"suspend":  store.StatusSuspended,
			"activate": store.StatusActive,
			"revoke":   store.StatusRevoked,
		}[action]

		var view store.TokenView
		if !*offline {
			view, err = control.NewClient(sock).SetTokenStatus(context.Background(), tokenID, targetStatus)
		}
		if *offline || err != nil {
			if !*offline && !isSocketUnavailable(err) {
				return err
			}
			st, oerr := store.Open(cfg.Storage.DataDir)
			if oerr != nil {
				return oerr
			}
			view, err = st.SetStatus(tokenID, targetStatus)
			if err != nil {
				return err
			}
		}
		if *asJSON {
			return printJSON(view)
		}
		fmt.Printf("Token %s status -> %s\n", view.TokenID, view.Status)
		return nil

	default:
		return fmt.Errorf("unknown token subcommand %q", action)
	}
}

func cmdLease(args []string) error {
	if len(args) < 1 || args[0] != "release" {
		return errors.New("usage: ffmpeg-gui-quorator lease release <trigger_key> [--config ...] [--socket ...] [--json]")
	}
	fs := flag.NewFlagSet("lease release", flag.ContinueOnError)
	confPath := fs.String("config", "", "Path to quorator.conf")
	sockFlag := fs.String("socket", "", "Unix control socket path")
	asJSON := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return errors.New("missing <trigger_key> argument")
	}
	triggerKey := fs.Arg(0)

	_, sock, err := resolveSocket(*confPath, *sockFlag)
	if err != nil {
		return err
	}
	res, err := control.NewClient(sock).ReleaseLease(context.Background(), triggerKey)
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(res)
	}
	if res.Released {
		fmt.Printf("Released lease %q\n", res.TriggerKey)
	} else {
		fmt.Printf("No active lease found for %q\n", res.TriggerKey)
	}
	return nil
}

func cmdReload(args []string) error {
	fs := flag.NewFlagSet("reload", flag.ContinueOnError)
	confPath := fs.String("config", "", "Path to quorator.conf")
	sockFlag := fs.String("socket", "", "Unix control socket path")
	asJSON := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, sock, err := resolveSocket(*confPath, *sockFlag)
	if err != nil {
		return err
	}
	res, err := control.NewClient(sock).Reload(context.Background())
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(res)
	}
	fmt.Printf("Reloaded (%s, listen=%s, tls=%s)\n", res.Status, res.Listen, res.TLSMode)
	return nil
}

func cmdAnnounce(args []string) error {
	fs := flag.NewFlagSet("announce", flag.ContinueOnError)
	confPath := fs.String("config", "", "Path to quorator.conf")
	sockFlag := fs.String("socket", "", "Unix control socket path")
	asJSON := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, sock, err := resolveSocket(*confPath, *sockFlag)
	if err != nil {
		return err
	}
	res, err := control.NewClient(sock).Announce(context.Background())
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(res)
	}
	fmt.Printf("Beacon sent: %t | Unicast contenders: %d/%d succeeded | Local IPs: %s\n",
		res.BeaconSent, res.ContendersSucceeded, res.ContendersAttempted, strings.Join(res.LocalIPs, ", "))
	for _, e := range res.Errors {
		fmt.Fprintf(os.Stderr, "  warning: %s\n", e)
	}
	return nil
}

func cmdVersion(args []string) error {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	info := version.Info()
	if *asJSON {
		return printJSON(info)
	}
	fmt.Printf("ffmpeg-gui-quorator %s (commit=%s, built=%s)\n", info.Version, info.Commit, info.BuildDate)
	return nil
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func emptyDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

func isSocketUnavailable(err error) bool {
	if err == nil {
		return false
	}
	var opErr *net.OpError
	return errors.As(err, &opErr) || errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), "no such file") || strings.Contains(err.Error(), "connection refused")
}
