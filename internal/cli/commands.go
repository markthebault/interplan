package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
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

const (
	defaultPort     = 37917
	stopWaitTimeout = 3 * time.Second
)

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
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if arg == "--agent-reply" || arg == "--agent-reply-file" || arg == "--timeout-ms" || arg == "--port" {
			i++
			continue
		}
		if arg == "help" || arg == "--help" || arg == "-h" {
			cmd.Name = "help"
			return cmd, nil
		}
		if arg == "version" || arg == "--version" || arg == "-v" {
			cmd.Name = "version"
			return cmd, nil
		}
	}
	var err error
	args, err = parseGlobalFlags(args, &cmd)
	if err != nil {
		return cmd, err
	}
	if len(args) == 0 {
		return cmd, nil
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
	if !known[args[0]] && isHTMLFile(args[0]) {
		args = append([]string{"open"}, args...)
	}
	cmd.Name = args[0]
	if _, ok := known[cmd.Name]; !ok {
		return cmd, fmt.Errorf("unknown command %q", cmd.Name)
	}
	fs := flag.NewFlagSet(cmd.Name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&cmd.JSON, "json", cmd.JSON, "print JSON")
	fs.BoolVar(&cmd.Reopen, "reopen", false, "reopen user-ended sessions")
	fs.BoolVar(&cmd.NoOpen, "no-open", cmd.NoOpen, "disable browser opening")
	fs.BoolVar(&cmd.Expose, "expose-external", cmd.Expose, "bind server to 0.0.0.0 and return a LAN URL")
	fs.BoolVar(&cmd.Takeover, "takeover", false, "replace an active poll listener")
	fs.IntVar(&cmd.Port, "port", cmd.Port, "server port")
	fs.StringVar(&cmd.AgentReply, "agent-reply", "", "send an agent reply message")
	fs.StringVar(&cmd.AgentReplyFile, "agent-reply-file", "", "read an agent reply message from a file or - for stdin")
	timeout := fs.Int("timeout-ms", 0, "poll timeout in milliseconds")

	var positional []string
	rest := args[1:]
	for len(rest) > 0 {
		if err := fs.Parse(rest); err != nil {
			return cmd, err
		}
		if fs.NArg() == 0 {
			break
		}
		consumed := len(rest) - fs.NArg()
		if consumed > 0 && rest[consumed-1] == "--" {
			positional = append(positional, fs.Args()...)
			break
		}
		positional = append(positional, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "port":
			cmd.PortSet = true
		case "agent-reply":
			cmd.AgentReplySet = true
		case "agent-reply-file":
			cmd.AgentReplyFileSet = true
		}
	})
	if cmd.Port <= 0 {
		return cmd, fmt.Errorf("--port requires a positive integer")
	}
	if *timeout > 0 {
		cmd.Timeout = time.Duration(*timeout) * time.Millisecond
	}
	if len(positional) > 0 {
		if cmd.Name == "playbook" {
			cmd.PlaybookID = positional[0]
		} else {
			cmd.File = positional[0]
		}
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
		return runList(stdout, store, cmd.JSON)
	case "open":
		return runOpen(stdout, stderr, cmd)
	case "poll":
		return runPoll(stdin, stdout, stderr, cmd)
	case "reply":
		return runReply(stdin, stdout, stderr, cmd)
	case "end":
		return runEnd(stdout, stderr, cmd)
	case "server":
		store, err := defaultStore()
		if err != nil {
			return err
		}
		return server.Serve(bindHost(cmd)+":"+strconv.Itoa(cmd.Port), store)
	default:
		return fmt.Errorf("unhandled command %q", cmd.Name)
	}
}

func writeHelp(stdout io.Writer) {
	fmt.Fprint(stdout, `Usage:
  interplan                         list sessions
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
  --port <port>                     local server port
  --timeout-ms <ms>                 bound a poll wait
  --takeover                        replace an existing active poll listener
  --agent-reply <message>           send an agent reply (with reply or before poll)
  --agent-reply-file <path>         read an agent reply from a file (or - for stdin)
  --version, -v                     print the binary version
  --help, -h                        show this help
`)
}

func runList(stdout io.Writer, store *session.Store, asJSON bool) error {
	state, err := store.Load()
	if err != nil {
		return err
	}
	out := protocol.SessionListResponse{NextStep: "Run `interplan <artifact.html>` to open a review session."}
	for _, s := range state.Sessions {
		out.Sessions = append(out.Sessions, protocol.SessionInfo{File: s.File, URL: s.URL, Status: s.Status})
	}
	return writeOutput(stdout, out, asJSON)
}

func runOpen(stdout, stderr io.Writer, cmd Command) error {
	file, err := session.CanonicalPath(cmd.File)
	if err != nil {
		return err
	}
	if err := ensureServer(cmd, stderr); err != nil {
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
		if err := platform.OpenBrowser(out.Session.URL); err != nil {
			fmt.Fprintf(stderr, "interplan: could not open browser: %v\n", err)
		}
	}
	return writeOutput(stdout, out, cmd.JSON)
}

func runPoll(stdin io.Reader, stdout, stderr io.Writer, cmd Command) error {
	replyMsg, err := resolveAgentReply(cmd, stdin)
	if err != nil {
		return err
	}
	file, err := session.CanonicalPath(cmd.File)
	if err != nil {
		return err
	}
	if err := ensureServer(cmd, stderr); err != nil {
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

func runReply(stdin io.Reader, stdout, stderr io.Writer, cmd Command) error {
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
	if err := ensureServer(cmd, stderr); err != nil {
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

func runEnd(stdout, stderr io.Writer, cmd Command) error {
	file, err := session.CanonicalPath(cmd.File)
	if err != nil {
		return err
	}
	if err := ensureServer(cmd, stderr); err != nil {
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
	metaPath := filepath.Join(filepath.Dir(stateFile), "server.json")
	return runStopWithMetaPath(stdout, cmd, metaPath, stopWaitTimeout)
}

func runStopWithMetaPath(stdout io.Writer, cmd Command, metaPath string, waitTimeout time.Duration) error {
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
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

	targetPort := defaultPort
	if cmd.PortSet {
		targetPort = cmd.Port
	} else if meta.Port > 0 {
		targetPort = meta.Port
	} else if cmd.Port > 0 {
		targetPort = cmd.Port
	}

	client := newAPIClient(targetPort)
	info, reachable, err := client.checkHealth()
	if !reachable {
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

	if meta.Port == targetPort {
		if err := os.Remove(metaPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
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
		if p, err := strconv.Atoi(raw); err == nil && p > 0 {
			return p
		}
	}
	return defaultPort
}

func requiresFile(name string) bool {
	return name == "open" || name == "poll" || name == "reply" || name == "end"
}

func isHTMLFile(path string) bool {
	lower := strings.ToLower(path)
	return strings.HasSuffix(lower, ".html") || strings.HasSuffix(lower, ".htm")
}

func parseGlobalFlags(args []string, cmd *Command) ([]string, error) {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			out = append(out, args[i:]...)
			break
		}
		if arg == "--agent-reply" || arg == "--agent-reply-file" || arg == "--timeout-ms" {
			out = append(out, arg)
			if i+1 < len(args) {
				i++
				out = append(out, args[i])
			}
			continue
		}
		switch {
		case arg == "--json":
			cmd.JSON = true
		case arg == "--no-open":
			cmd.NoOpen = true
		case arg == "--expose-external":
			cmd.Expose = true
		case arg == "--port":
			i++
			if i >= len(args) {
				return nil, fmt.Errorf("--port requires a value")
			}
			p, err := strconv.Atoi(args[i])
			if err != nil || p <= 0 {
				return nil, fmt.Errorf("--port requires a positive integer")
			}
			cmd.Port = p
			cmd.PortSet = true
		case strings.HasPrefix(arg, "--port="):
			p, err := strconv.Atoi(strings.TrimPrefix(arg, "--port="))
			if err != nil || p <= 0 {
				return nil, fmt.Errorf("--port requires a positive integer")
			}
			cmd.Port = p
			cmd.PortSet = true
		default:
			out = append(out, arg)
		}
	}
	return out, nil
}

func ensureServer(cmd Command, stderr io.Writer) error {
	client := newAPIClient(cmd.Port)
	if client.health() {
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

func externalHost() (string, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "", err
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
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
			if ip == nil || ip.IsLoopback() {
				continue
			}
			if ipv4 := ip.To4(); ipv4 != nil {
				return ipv4.String(), nil
			}
		}
	}
	return "", fmt.Errorf("could not find a non-loopback IPv4 address for --expose-external")
}
