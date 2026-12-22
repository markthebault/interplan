package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/markthebault/interplan/internal/platform"
	"github.com/markthebault/interplan/internal/protocol"
	"github.com/markthebault/interplan/internal/server"
	"github.com/markthebault/interplan/internal/session"
)

const stopWaitTimeout = 3 * time.Second

type Command struct {
	Name              string
	File              string
	PlaybookID        string
	JSON              bool
	Reopen            bool
	NoOpen            bool
	Expose            bool
	Takeover          bool
	Port              int
	PortSet           bool
	AgentReply        string
	AgentReplySet     bool
	AgentReplyFile    string
	AgentReplyFileSet bool
	Timeout           time.Duration
}

func Normalize(args []string) (Command, error) {
	cmd := Command{Name: "list", Port: portFromEnv()}

	var positional []string
	afterDoubleDash := false
	timeoutMs := 0

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if afterDoubleDash {
			positional = append(positional, arg)
			continue
		}
		if arg == "--" {
			afterDoubleDash = true
			continue
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			if len(positional) == 0 && (arg == "help" || arg == "version") {
				cmd.Name = arg
				return cmd, nil
			}
			positional = append(positional, arg)
			continue
		}
		if strings.HasPrefix(arg, "---") {
			return cmd, fmt.Errorf("bad flag syntax: %s", arg)
		}
		trimmed := strings.TrimPrefix(arg, "--")
		if trimmed == arg {
			trimmed = strings.TrimPrefix(arg, "-")
		}
		name, val, hasEq := strings.Cut(trimmed, "=")

		switch name {
		case "help", "h":
			cmd.Name = "help"
			return cmd, nil
		case "version", "v":
			cmd.Name = "version"
			return cmd, nil
		case "json":
			b, err := parseBoolFlag(name, val, hasEq)
			if err != nil {
				return cmd, err
			}
			cmd.JSON = b
		case "reopen":
			b, err := parseBoolFlag(name, val, hasEq)
			if err != nil {
				return cmd, err
			}
			cmd.Reopen = b
		case "no-open":
			b, err := parseBoolFlag(name, val, hasEq)
			if err != nil {
				return cmd, err
			}
			cmd.NoOpen = b
		case "expose-external":
			b, err := parseBoolFlag(name, val, hasEq)
			if err != nil {
				return cmd, err
			}
			cmd.Expose = b
		case "takeover":
			b, err := parseBoolFlag(name, val, hasEq)
			if err != nil {
				return cmd, err
			}
			cmd.Takeover = b
		case "port":
			raw, err := nextFlagValue(name, val, hasEq, args, &i)
			if err != nil {
				return cmd, err
			}
			p, err := strconv.Atoi(raw)
			if err != nil || p < 1 || p > 65535 {
				return cmd, fmt.Errorf("--port requires an integer between 1 and 65535")
			}
			cmd.Port = p
			cmd.PortSet = true
		case "timeout-ms":
			raw, err := nextFlagValue(name, val, hasEq, args, &i)
			if err != nil {
				return cmd, err
			}
			ms, err := strconv.Atoi(raw)
			if err != nil {
				return cmd, fmt.Errorf("--timeout-ms requires an integer")
			}
			if ms < 0 {
				return cmd, fmt.Errorf("--timeout-ms must not be negative")
			}
			timeoutMs = ms
		case "agent-reply":
			raw, err := nextFlagValue(name, val, hasEq, args, &i)
			if err != nil {
				return cmd, err
			}
			cmd.AgentReply = raw
			cmd.AgentReplySet = true
		case "agent-reply-file":
			raw, err := nextFlagValue(name, val, hasEq, args, &i)
			if err != nil {
				return cmd, err
			}
			cmd.AgentReplyFile = raw
			cmd.AgentReplyFileSet = true
		default:
			return cmd, fmt.Errorf("flag provided but not defined: -%s", name)
		}
	}

	known := map[string]bool{
		"list":     true,
		"open":     true,
		"poll":     true,
		"reply":    true,
		"end":      true,
		"server":   true,
		"stop":     true,
		"playbook": true,
		"design":   true,
		"help":     true,
		"version":  true,
	}

	if len(positional) > 0 {
		if !known[positional[0]] && isHTMLFile(positional[0]) {
			positional = append([]string{"open"}, positional...)
		}
		cmd.Name = positional[0]
		if !known[cmd.Name] {
			return cmd, fmt.Errorf("unknown command %q", cmd.Name)
		}
		restPos := positional[1:]
		switch {
		case requiresFile(cmd.Name):
			if len(restPos) == 0 {
				return cmd, fmt.Errorf("%s requires an html file", cmd.Name)
			}
			if len(restPos) > 1 {
				return cmd, fmt.Errorf("unexpected extra argument %q for %s", restPos[1], cmd.Name)
			}
			cmd.File = restPos[0]
		case cmd.Name == "playbook":
			if len(restPos) > 1 {
				return cmd, fmt.Errorf("unexpected extra argument %q for playbook", restPos[1])
			}
			if len(restPos) == 1 {
				cmd.PlaybookID = restPos[0]
			}
		default:
			if len(restPos) > 0 {
				return cmd, fmt.Errorf("unexpected argument %q for %s", restPos[0], cmd.Name)
			}
		}
	}

	if cmd.Port < 1 || cmd.Port > 65535 {
		return cmd, fmt.Errorf("--port requires an integer between 1 and 65535")
	}
	if timeoutMs > 0 {
		cmd.Timeout = time.Duration(timeoutMs) * time.Millisecond
	}
	if cmd.AgentReplySet && cmd.AgentReplyFileSet {
		return cmd, fmt.Errorf("--agent-reply and --agent-reply-file cannot be used together")
	}
	if cmd.AgentReplySet && strings.TrimSpace(cmd.AgentReply) == "" {
		return cmd, fmt.Errorf("--agent-reply requires a non-empty message")
	}
	if cmd.AgentReplyFileSet && strings.TrimSpace(cmd.AgentReplyFile) == "" {
		return cmd, fmt.Errorf("--agent-reply-file requires a file path or - for stdin")
	}
	if requiresFile(cmd.Name) && cmd.File == "" {
		return cmd, fmt.Errorf("%s requires an html file", cmd.Name)
	}
	if requiresFile(cmd.Name) && !isHTMLFile(cmd.File) {
		return cmd, fmt.Errorf("%s requires a .html or .htm file", cmd.Name)
	}
	if cmd.Name == "reply" && !cmd.AgentReplySet && !cmd.AgentReplyFileSet {
		return cmd, fmt.Errorf("reply requires --agent-reply or --agent-reply-file")
	}
	return cmd, nil
}

func parseBoolFlag(name, val string, hasEq bool) (bool, error) {
	if !hasEq {
		return true, nil
	}
	b, err := strconv.ParseBool(val)
	if err != nil {
		return false, fmt.Errorf("invalid boolean value %q for --%s", val, name)
	}
	return b, nil
}

func nextFlagValue(name, val string, hasEq bool, args []string, idx *int) (string, error) {
	if hasEq {
		return val, nil
	}
	if *idx+1 >= len(args) {
		return "", fmt.Errorf("--%s requires a value", name)
	}
	*idx++
	return args[*idx], nil
}

func Run(args []string, stdout, stderr io.Writer) error {
	return runWithInput(args, os.Stdin, stdout, stderr)
}

func runWithInput(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	cmd, err := Normalize(args)
	if err != nil {
		return err
	}
	switch cmd.Name {
	case "help":
		writeHelp(stdout)
		return nil
	case "version":
		writeVersion(stdout)
		return nil
	case "playbook":
		return runPlaybook(stdout, cmd)
	case "design":
		return runDesign(stdout, cmd)
	case "stop":
		return runStop(stdout, cmd)
	case "list":
		store, err := defaultStore()
		if err != nil {
			return err
		}
		return runList(stdout, cmd, store)
	case "open":
		return runOpen(stdout, stderr, cmd)
	case "poll":
		return runPoll(stdin, stdout, cmd)
	case "reply":
		return runReply(stdin, stdout, cmd)
	case "end":
		return runEnd(stdout, cmd)
	case "server":
		store, err := defaultStore()
		if err != nil {
			return err
		}
		return server.Serve(net.JoinHostPort(bindHost(cmd), strconv.Itoa(cmd.Port)), store)
	default:
		return fmt.Errorf("unhandled command %q", cmd.Name)
	}
}

func writeHelp(stdout io.Writer) {
	fmt.Fprintf(stdout, `Usage:
  interplan                         list sessions
  interplan list                    list sessions
  interplan <file.html>             open or resume a browser review session
  interplan open <file.html>        open or resume a browser review session
  interplan poll <file.html>        wait for browser feedback
  interplan reply <file.html>       send an agent reply to the browser chat
  interplan end <file.html>         end a session from the agent side
  interplan server                  run the local server in the foreground
  interplan stop                    stop the running local server
  interplan playbook [id]           list playbooks or print artifact guidance
  interplan design                  print design guidance and opt-in snippets
  interplan --version               print the binary version
  interplan help                    show this help

Flags:
  --json                            print JSON instead of TOON
  --no-open                         disable browser opening
  --expose-external                 bind to 0.0.0.0 and return a LAN URL
  --reopen                          reopen user-ended sessions
  --port <port>                     local server port (default %d)
  --timeout-ms <ms>                 bound a poll wait
  --takeover                        replace an existing active poll listener
  --agent-reply <message>           send an agent reply (with reply or before poll)
  --agent-reply-file <path>         read an agent reply from a file (or - for stdin)
  --version, -v                     print the binary version
  --help, -h                        show this help
`, protocol.DefaultPort)
}

func runList(stdout io.Writer, cmd Command, store *session.Store) error {
	client := newAPIClient(cmd.Port)
	if client.health() {
		out, err := client.listSessions()
		if err == nil {
			return writeOutput(stdout, out, cmd.JSON)
		}
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode != http.StatusNotFound {
			return err
		}
	}
	state, err := store.Load()
	if err != nil {
		return err
	}
	out := protocol.SessionListResponse{NextStep: "Run `interplan <artifact.html>` to open a review session."}
	for _, s := range state.Sessions {
		out.Sessions = append(out.Sessions, protocol.SessionInfo{File: s.File, URL: s.URL, Status: s.Status})
	}
	return writeOutput(stdout, out, cmd.JSON)
}

func runOpen(stdout, stderr io.Writer, cmd Command) error {
	file, err := session.CanonicalPath(cmd.File)
	if err != nil {
		return err
	}
	if err := ensureServer(cmd); err != nil {
		return err
	}
	publicHost := ""
	if cmd.Expose {
		publicHost, err = externalHost()
		if err != nil {
			return err
		}
	}
	client := newAPIClient(cmd.Port)
	out, status, err := client.open(file, cmd.Reopen, publicHost)
	if status == 409 {
		_ = writeOutput(stdout, out, cmd.JSON)
		return nil
	}
	if err != nil {
		return err
	}
	if !cmd.NoOpen && os.Getenv("INTERPLAN_NO_OPEN") != "1" {
		expectedHost := "127.0.0.1"
		if publicHost != "" {
			expectedHost = publicHost
		}
		if err := validateSessionURL(out.Session.URL, expectedHost, cmd.Port); err != nil {
			fmt.Fprintf(stderr, "interplan: refusing to open unexpected session URL: %v\n", err)
		} else if err := platform.OpenBrowser(out.Session.URL); err != nil {
			fmt.Fprintf(stderr, "interplan: could not open browser: %v\n", err)
		}
	}
	return writeOutput(stdout, out, cmd.JSON)
}

func validateSessionURL(rawURL, expectedHost string, expectedPort int) error {
	if err := platform.ValidateBrowserURL(rawURL); err != nil {
		return err
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	if expectedHost == "" {
		expectedHost = "127.0.0.1"
	}
	if !strings.EqualFold(u.Hostname(), expectedHost) {
		return fmt.Errorf("unexpected session URL host %q (expected %q)", u.Hostname(), expectedHost)
	}
	wantPort := strconv.Itoa(expectedPort)
	if u.Port() != wantPort {
		return fmt.Errorf("unexpected session URL port %q (expected %q)", u.Port(), wantPort)
	}
	if !strings.HasPrefix(u.Path, "/session/") || len(u.Path) <= len("/session/") {
		return fmt.Errorf("unexpected session URL path %q", u.Path)
	}
	return nil
}

func runPoll(stdin io.Reader, stdout io.Writer, cmd Command) error {
	replyMsg, err := resolveAgentReply(cmd, stdin)
	if err != nil {
		return err
	}
	file, err := session.CanonicalPath(cmd.File)
	if err != nil {
		return err
	}
	if err := ensureServer(cmd); err != nil {
		return err
	}
	client := newAPIClient(cmd.Port)
	if replyMsg != "" {
		if err := client.agentReply(file, replyMsg); err != nil {
			return err
		}
	}
	poll, err := client.poll(file, cmd.Timeout, cmd.Takeover)
	if err != nil {
		return err
	}
	return writeOutput(stdout, poll, cmd.JSON)
}

func runReply(stdin io.Reader, stdout io.Writer, cmd Command) error {
	replyMsg, err := resolveAgentReply(cmd, stdin)
	if err != nil {
		return err
	}
	if replyMsg == "" {
		return fmt.Errorf("reply requires a non-empty message")
	}
	file, err := session.CanonicalPath(cmd.File)
	if err != nil {
		return err
	}
	if err := ensureServer(cmd); err != nil {
		return err
	}
	client := newAPIClient(cmd.Port)
	if err := client.agentReply(file, replyMsg); err != nil {
		return err
	}
	out := protocol.ReplyResponse{
		Reply: protocol.ReplyInfo{
			File:   file,
			Status: "sent",
		},
		NextStep: "Reply delivered to browser.",
	}
	return writeOutput(stdout, out, cmd.JSON)
}

func runEnd(stdout io.Writer, cmd Command) error {
	file, err := session.CanonicalPath(cmd.File)
	if err != nil {
		return err
	}
	if err := ensureServer(cmd); err != nil {
		return err
	}
	out, err := newAPIClient(cmd.Port).end(file)
	if err != nil {
		return err
	}
	return writeOutput(stdout, out, cmd.JSON)
}

func runStop(stdout io.Writer, cmd Command) error {
	stateFile, err := platform.StateFile()
	if err != nil {
		return err
	}
	targetPort := cmd.Port
	if targetPort <= 0 {
		targetPort = protocol.DefaultPort
	}
	metaPath := resolveStopMetaPath(stateFile, targetPort)
	return runStopWithMetaPath(stdout, cmd, metaPath, stopWaitTimeout)
}

func resolveStopMetaPath(stateFile string, targetPort int) string {
	primary := platform.ServerMetaPath(stateFile, targetPort)
	if _, err := os.Stat(primary); err == nil {
		return primary
	}
	if targetPort != protocol.DefaultPort {
		legacy := filepath.Join(filepath.Dir(stateFile), "server.json")
		if meta, ok := readServerMetaFile(legacy); ok && meta.Port == targetPort {
			return legacy
		}
	}
	return primary
}

func readServerMetaFile(path string) (protocol.ServerMetadata, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return protocol.ServerMetadata{}, false
	}
	var meta protocol.ServerMetadata
	if err := json.Unmarshal(raw, &meta); err != nil {
		return protocol.ServerMetadata{}, false
	}
	return meta, true
}

func loadServerToken(port int) string {
	if port <= 0 {
		return ""
	}
	stateFile, err := platform.StateFile()
	if err != nil {
		return ""
	}
	primary := platform.ServerMetaPath(stateFile, port)
	if meta, ok := readServerMetaFile(primary); ok && meta.Port == port {
		return meta.Token
	}
	if port != protocol.DefaultPort {
		legacy := filepath.Join(filepath.Dir(stateFile), "server.json")
		if meta, ok := readServerMetaFile(legacy); ok && meta.Port == port {
			return meta.Token
		}
	}
	return ""
}

func runStopWithMetaPath(stdout io.Writer, cmd Command, metaPath string, waitTimeout time.Duration) error {
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if cmd.PortSet {
				client := newAPIClientForHost("127.0.0.1", cmd.Port)
				info, reachable, healthErr := client.checkHealth()
				if reachable {
					if healthErr == nil && info.OK && info.Name == "interplan" {
						return fmt.Errorf("no server metadata found for port %d (%s); refusing to stop without matching token", cmd.Port, metaPath)
					}
					return fmt.Errorf("server on port %d is not a healthy interplan instance", cmd.Port)
				}
			}
			return writeOutput(stdout, protocol.StopResponse{
				Server:   protocol.ServerStatus{Status: "not-running"},
				NextStep: "No Interplan server was running.",
			}, cmd.JSON)
		}
		return err
	}
	var meta protocol.ServerMetadata
	if err := json.Unmarshal(raw, &meta); err != nil {
		return fmt.Errorf("read %s: %w", metaPath, err)
	}

	targetPort := protocol.DefaultPort
	if cmd.PortSet {
		targetPort = cmd.Port
	} else if meta.Port > 0 {
		targetPort = meta.Port
	} else if cmd.Port > 0 {
		targetPort = cmd.Port
	}

	if meta.Port != targetPort {
		perPortPath := platform.ServerMetaPath(filepath.Join(filepath.Dir(metaPath), "state.json"), targetPort)
		if perPortPath != metaPath {
			if perPortMeta, ok := readServerMetaFile(perPortPath); ok && perPortMeta.Port == targetPort {
				meta = perPortMeta
				metaPath = perPortPath
			}
		}
		if meta.Port != targetPort {
			return fmt.Errorf("no matching server metadata for port %d (%s belongs to port %d); refusing to send token to another port", targetPort, metaPath, meta.Port)
		}
	}

	client := newAPIClientForHost("127.0.0.1", targetPort)
	info, reachable, err := client.checkHealth()
	if !reachable {
		_ = os.Remove(metaPath)
		return writeOutput(stdout, protocol.StopResponse{
			Server:   protocol.ServerStatus{Status: "not-running"},
			NextStep: "No Interplan server was running.",
		}, cmd.JSON)
	}
	if err != nil || !info.OK || info.Name != "interplan" {
		return fmt.Errorf("server on port %d is not a healthy interplan instance", targetPort)
	}

	if err := client.shutdown(meta.Token); err != nil {
		return err
	}

	deadline := time.Now().Add(waitTimeout)
	stopped := false
	for {
		_, stillReachable, _ := client.checkHealth()
		if !stillReachable {
			stopped = true
			break
		}
		if !time.Now().Before(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !stopped {
		return fmt.Errorf("interplan server on port %d did not stop within %s", targetPort, waitTimeout)
	}

	if err := os.Remove(metaPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	return writeOutput(stdout, protocol.StopResponse{
		Server:   protocol.ServerStatus{Status: "stopped", Port: targetPort},
		NextStep: "Interplan server stopped.",
	}, cmd.JSON)
}

func runPlaybook(stdout io.Writer, cmd Command) error {
	if cmd.PlaybookID == "" {
		return writeOutput(stdout, listPlaybooks(), cmd.JSON)
	}
	out, err := getPlaybook(cmd.PlaybookID)
	if err != nil {
		return err
	}
	return writeOutput(stdout, out, cmd.JSON)
}

func runDesign(stdout io.Writer, cmd Command) error {
	return writeOutput(stdout, getDesignGuidance(), cmd.JSON)
}

func resolveAgentReply(cmd Command, stdin io.Reader) (string, error) {
	if cmd.AgentReplySet && cmd.AgentReplyFileSet {
		return "", fmt.Errorf("--agent-reply and --agent-reply-file cannot be used together")
	}
	if cmd.AgentReplyFileSet {
		var data []byte
		var err error
		if cmd.AgentReplyFile == "-" {
			if stdin == nil {
				return "", fmt.Errorf("--agent-reply-file - requires readable stdin")
			}
			data, err = io.ReadAll(stdin)
		} else {
			data, err = os.ReadFile(cmd.AgentReplyFile)
		}
		if err != nil {
			return "", err
		}
		msg := strings.TrimSpace(string(data))
		if msg == "" {
			return "", fmt.Errorf("--agent-reply-file requires a non-empty message")
		}
		return msg, nil
	}
	if cmd.AgentReplySet {
		msg := strings.TrimSpace(cmd.AgentReply)
		if msg == "" {
			return "", fmt.Errorf("--agent-reply requires a non-empty message")
		}
		return msg, nil
	}
	return "", nil
}

func defaultStore() (*session.Store, error) {
	path, err := platform.StateFile()
	if err != nil {
		return nil, err
	}
	return session.NewStore(path), nil
}

func portFromEnv() int {
	if raw := os.Getenv("INTERPLAN_PORT"); raw != "" {
		if p, err := strconv.Atoi(raw); err == nil && p >= 1 && p <= 65535 {
			return p
		}
	}
	return protocol.DefaultPort
}

func requiresFile(name string) bool {
	return name == "open" || name == "poll" || name == "reply" || name == "end"
}

func isHTMLFile(path string) bool {
	lower := strings.ToLower(path)
	return strings.HasSuffix(lower, ".html") || strings.HasSuffix(lower, ".htm")
}

func ensureServer(cmd Command) error {
	client := newAPIClientForHost("127.0.0.1", cmd.Port)
	info, reachable, err := client.checkHealth()
	if reachable {
		if err == nil && info.OK && info.Name == "interplan" && info.ProtocolVersion >= 2 {
			if cmd.Expose {
				host, err := externalHost()
				if err != nil {
					return err
				}
				if !newAPIClientForHost(host, cmd.Port).health() {
					return fmt.Errorf("server is already running on 127.0.0.1:%d; restart it with --expose-external to bind 0.0.0.0", cmd.Port)
				}
			}
			return nil
		}
		if err == nil && info.Name == "interplan" && info.ProtocolVersion < 2 {
			return fmt.Errorf("port %d is occupied by an incompatible interplan server (protocol version %d); stop it or pass --port <port>", cmd.Port, info.ProtocolVersion)
		}
		return fmt.Errorf("port %d is already in use by another service; stop that service or pass --port <port>", cmd.Port)
	}
	if conn, dialErr := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(cmd.Port)), 200*time.Millisecond); dialErr == nil {
		_ = conn.Close()
		return fmt.Errorf("port %d is already in use by another service; stop that service or pass --port <port>", cmd.Port)
	}
	exe, err := platform.CurrentExecutable()
	if err != nil {
		return err
	}
	args := []string{"server", "--port", strconv.Itoa(cmd.Port)}
	if cmd.Expose {
		args = append(args, "--expose-external")
	}
	if err := platform.StartDetached(exe, args...); err != nil {
		return err
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		if client.health() {
			return nil
		}
	}
	return fmt.Errorf("server did not become healthy on port %d", cmd.Port)
}

func bindHost(cmd Command) string {
	if cmd.Expose {
		return "0.0.0.0"
	}
	return "127.0.0.1"
}

func probeOutboundIPv4() (string, bool) {
	conn, err := net.DialTimeout("udp4", "8.8.8.8:80", 200*time.Millisecond)
	if err != nil {
		return "", false
	}
	defer conn.Close()
	addr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || addr.IP == nil {
		return "", false
	}
	ipv4 := addr.IP.To4()
	if ipv4 == nil || ipv4.IsLoopback() || ipv4.IsLinkLocalUnicast() || ipv4.IsUnspecified() {
		return "", false
	}
	return ipv4.String(), true
}

func isContainerInterface(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasPrefix(lower, "docker") ||
		strings.HasPrefix(lower, "br-") ||
		strings.HasPrefix(lower, "veth") ||
		strings.HasPrefix(lower, "cni")
}

func externalHost() (string, error) {
	if ip, ok := probeOutboundIPv4(); ok {
		return ip, nil
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return "", err
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if isContainerInterface(iface.Name) {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch value := addr.(type) {
			case *net.IPNet:
				ip = value.IP
			case *net.IPAddr:
				ip = value.IP
			}
			if ip == nil {
				continue
			}
			ipv4 := ip.To4()
			if ipv4 == nil || ipv4.IsLoopback() || ipv4.IsLinkLocalUnicast() || ipv4.IsUnspecified() {
				continue
			}
			return ipv4.String(), nil
		}
	}
	return "", fmt.Errorf("could not find a non-loopback IPv4 address for --expose-external")
}
