package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/markthebault/interplan/internal/platform"
	"github.com/markthebault/interplan/internal/protocol"
	"github.com/markthebault/interplan/internal/session"
	toon "github.com/toon-format/toon-go"
)

func TestNormalizeHelp(t *testing.T) {
	for _, args := range [][]string{{"help"}, {"--help"}, {"-h"}, {"open", "--help"}} {
		cmd, err := Normalize(args)
		if err != nil {
			t.Fatalf("Normalize(%v): %v", args, err)
		}
		if cmd.Name != "help" {
			t.Fatalf("Normalize(%v) = %+v", args, cmd)
		}
	}
}

func TestNormalizeVersion(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"--version"}, {"-v"}, {"open", "--version"}} {
		cmd, err := Normalize(args)
		if err != nil {
			t.Fatalf("Normalize(%v): %v", args, err)
		}
		if cmd.Name != "version" {
			t.Fatalf("Normalize(%v) = %+v", args, cmd)
		}
	}
}

func TestNormalizeListCommand(t *testing.T) {
	cmd, err := Normalize([]string{"list"})
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	if cmd.Name != "list" {
		t.Fatalf("Command = %+v", cmd)
	}
}

func TestNormalizeBareHTMLPath(t *testing.T) {
	cmd, err := Normalize([]string{"/tmp/doc.html"})
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	if cmd.Name != "open" || cmd.File != "/tmp/doc.html" {
		t.Fatalf("Command = %+v", cmd)
	}
}

func TestNormalizeBareHTMPath(t *testing.T) {
	cmd, err := Normalize([]string{"/tmp/doc.htm"})
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	if cmd.Name != "open" || cmd.File != "/tmp/doc.htm" {
		t.Fatalf("Command = %+v", cmd)
	}
}

func TestNormalizeSymmetricFlagPlacement(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want func(Command) bool
	}{
		{
			name: "reopen before bare html",
			args: []string{"--reopen", "/tmp/doc.html"},
			want: func(c Command) bool { return c.Name == "open" && c.Reopen && c.File == "/tmp/doc.html" },
		},
		{
			name: "reopen after open",
			args: []string{"open", "--reopen", "/tmp/doc.html"},
			want: func(c Command) bool { return c.Name == "open" && c.Reopen && c.File == "/tmp/doc.html" },
		},
		{
			name: "flags after bare html",
			args: []string{"/tmp/doc.html", "--reopen", "--no-open", "--json", "--expose-external", "--port", "42001"},
			want: func(c Command) bool {
				return c.Name == "open" && c.File == "/tmp/doc.html" && c.Reopen && c.NoOpen && c.JSON && c.Expose && c.Port == 42001 && c.PortSet
			},
		},
		{
			name: "takeover before poll subcommand",
			args: []string{"--takeover", "--json", "poll", "/tmp/doc.html"},
			want: func(c Command) bool { return c.Name == "poll" && c.Takeover && c.JSON && c.File == "/tmp/doc.html" },
		},
		{
			name: "equals syntax flags",
			args: []string{"--port=42002", "--reopen=true", "--no-open=true", "/tmp/doc.html"},
			want: func(c Command) bool {
				return c.Name == "open" && c.Port == 42002 && c.PortSet && c.Reopen && c.NoOpen && c.File == "/tmp/doc.html"
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd, err := Normalize(tc.args)
			if err != nil {
				t.Fatalf("Normalize(%v): %v", tc.args, err)
			}
			if !tc.want(cmd) {
				t.Fatalf("Normalize(%v) = %+v", tc.args, cmd)
			}
		})
	}
}

func TestNormalizeDoubleDashHandling(t *testing.T) {
	// -- as the value of --agent-reply must NOT terminate flag parsing.
	cmd, err := Normalize([]string{"poll", "--agent-reply", "--", "/tmp/doc.html", "--json", "--takeover"})
	if err != nil {
		t.Fatalf("Normalize(--agent-reply --): %v", err)
	}
	if cmd.Name != "poll" || cmd.AgentReply != "--" || !cmd.AgentReplySet || cmd.File != "/tmp/doc.html" || !cmd.JSON || !cmd.Takeover {
		t.Fatalf("Command = %+v", cmd)
	}

	// Real -- terminator lets dash-prefixed filenames pass as positional args.
	cmd, err = Normalize([]string{"open", "--", "-weird.html"})
	if err != nil {
		t.Fatalf("Normalize(open -- -weird.html): %v", err)
	}
	if cmd.Name != "open" || cmd.File != "-weird.html" {
		t.Fatalf("Command = %+v", cmd)
	}

	// Flags after real -- terminator become positional arguments and trigger extra-arg rejection.
	if _, err := Normalize([]string{"open", "--", "/tmp/doc.html", "--json"}); err == nil {
		t.Fatal("expected extra positional argument error for flag after --")
	}
}

func TestNormalizePortTimeoutAndExtraPositionalValidation(t *testing.T) {
	// Valid boundary ports and zero timeout.
	for _, port := range []string{"1", "65535"} {
		cmd, err := Normalize([]string{"list", "--port", port})
		if err != nil {
			t.Fatalf("Normalize(--port %s): %v", port, err)
		}
		if strconv.Itoa(cmd.Port) != port || !cmd.PortSet {
			t.Fatalf("Command = %+v", cmd)
		}
	}
	if cmd, err := Normalize([]string{"poll", "/tmp/doc.html", "--timeout-ms", "0"}); err != nil || cmd.Timeout != 0 {
		t.Fatalf("Normalize(--timeout-ms 0) = %+v, %v", cmd, err)
	}

	cases := []struct {
		name string
		args []string
		want string
	}{
		{"port zero", []string{"open", "--port", "0", "/tmp/doc.html"}, "between 1 and 65535"},
		{"port negative", []string{"open", "--port", "-5", "/tmp/doc.html"}, "between 1 and 65535"},
		{"port above 65535", []string{"open", "--port", "65536", "/tmp/doc.html"}, "between 1 and 65535"},
		{"port non-int", []string{"--port=abc", "list"}, "between 1 and 65535"},
		{"negative timeout-ms", []string{"poll", "/tmp/doc.html", "--timeout-ms", "-1"}, "must not be negative"},
		{"negative timeout-ms equals", []string{"poll", "/tmp/doc.html", "--timeout-ms=-50"}, "must not be negative"},
		{"extra positional for open", []string{"open", "/tmp/a.html", "/tmp/b.html"}, "unexpected extra argument"},
		{"extra positional for list", []string{"list", "extra"}, "unexpected argument"},
		{"extra positional for stop", []string{"stop", "extra"}, "unexpected argument"},
		{"extra positional for design", []string{"design", "extra"}, "unexpected argument"},
		{"extra positional for server", []string{"server", "extra"}, "unexpected argument"},
		{"extra positional for playbook", []string{"playbook", "diagram", "extra"}, "unexpected extra argument"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Normalize(tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Normalize(%v) err = %v, want substring %q", tc.args, err, tc.want)
			}
		})
	}
}

func TestNormalizePollFlags(t *testing.T) {
	cmd, err := Normalize([]string{"poll", "--json", "--agent-reply", "Done", "--timeout-ms", "50", "/tmp/doc.html"})
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	if cmd.Name != "poll" || !cmd.JSON || cmd.AgentReply != "Done" || !cmd.AgentReplySet || cmd.Timeout == 0 {
		t.Fatalf("Command = %+v", cmd)
	}
}

func TestNormalizePollTakeoverAndReplyFile(t *testing.T) {
	cmd, err := Normalize([]string{"poll", "/tmp/doc.html", "--takeover", "--agent-reply-file", "-"})
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	if cmd.Name != "poll" || cmd.File != "/tmp/doc.html" || !cmd.Takeover || !cmd.AgentReplyFileSet || cmd.AgentReplyFile != "-" {
		t.Fatalf("Command = %+v", cmd)
	}
}

func TestNormalizePollReplyErrors(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "mutually exclusive",
			args: []string{"poll", "/tmp/doc.html", "--agent-reply", "hi", "--agent-reply-file", "/tmp/msg.md"},
			want: "cannot be used together",
		},
		{
			name: "explicit empty agent-reply",
			args: []string{"poll", "/tmp/doc.html", "--agent-reply", ""},
			want: "--agent-reply requires a non-empty message",
		},
		{
			name: "whitespace agent-reply",
			args: []string{"poll", "/tmp/doc.html", "--agent-reply", "   \n\t  "},
			want: "--agent-reply requires a non-empty message",
		},
		{
			name: "empty agent-reply-file",
			args: []string{"poll", "/tmp/doc.html", "--agent-reply-file", ""},
			want: "--agent-reply-file requires a file path",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Normalize(tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Normalize(%v) err = %v, want substring %q", tc.args, err, tc.want)
			}
		})
	}
}

func TestNormalizeReplyCommand(t *testing.T) {
	cmd, err := Normalize([]string{"reply", "/tmp/doc.html", "--agent-reply", "help"})
	if err != nil {
		t.Fatalf("Normalize reply with value 'help': %v", err)
	}
	if cmd.Name != "reply" || cmd.File != "/tmp/doc.html" || cmd.AgentReply != "help" || !cmd.AgentReplySet {
		t.Fatalf("Command = %+v", cmd)
	}

	cmd, err = Normalize([]string{"reply", "--agent-reply-file", "/tmp/msg.md", "/tmp/doc.html", "--json"})
	if err != nil {
		t.Fatalf("Normalize reply with file: %v", err)
	}
	if cmd.Name != "reply" || cmd.File != "/tmp/doc.html" || cmd.AgentReplyFile != "/tmp/msg.md" || !cmd.AgentReplyFileSet || !cmd.JSON {
		t.Fatalf("Command = %+v", cmd)
	}

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"reply"}, "reply requires an html file"},
		{[]string{"reply", "/tmp/doc.txt", "--agent-reply", "ok"}, "reply requires a .html or .htm file"},
		{[]string{"reply", "/tmp/doc.html"}, "reply requires --agent-reply or --agent-reply-file"},
		{[]string{"reply", "/tmp/doc.html", "--agent-reply", "a", "--agent-reply-file", "b"}, "cannot be used together"},
		{[]string{"reply", "/tmp/doc.html", "--agent-reply", "   "}, "--agent-reply requires a non-empty message"},
	} {
		if _, err := Normalize(tc.args); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("Normalize(%v) err = %v, want %q", tc.args, err, tc.want)
		}
	}
}

func TestNormalizeStopPlaybookDesign(t *testing.T) {
	cmd, err := Normalize([]string{"stop"})
	if err != nil {
		t.Fatalf("Normalize(stop): %v", err)
	}
	if cmd.Name != "stop" || cmd.PortSet {
		t.Fatalf("Command = %+v", cmd)
	}

	cmd, err = Normalize([]string{"stop", "--port", "41234", "--json"})
	if err != nil {
		t.Fatalf("Normalize(stop --port): %v", err)
	}
	if cmd.Name != "stop" || cmd.Port != 41234 || !cmd.PortSet || !cmd.JSON {
		t.Fatalf("Command = %+v", cmd)
	}

	cmd, err = Normalize([]string{"playbook", "diagram", "--json"})
	if err != nil {
		t.Fatalf("Normalize(playbook diagram --json): %v", err)
	}
	if cmd.Name != "playbook" || cmd.PlaybookID != "diagram" || !cmd.JSON {
		t.Fatalf("Command = %+v", cmd)
	}

	cmd, err = Normalize([]string{"design", "--json"})
	if err != nil {
		t.Fatalf("Normalize(design --json): %v", err)
	}
	if cmd.Name != "design" || !cmd.JSON {
		t.Fatalf("Command = %+v", cmd)
	}
}

func TestNormalizeGlobalPortAndNoOpen(t *testing.T) {
	cmd, err := Normalize([]string{"--port", "49001", "--no-open", "open", "/tmp/doc.html"})
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	if cmd.Port != 49001 || !cmd.PortSet || !cmd.NoOpen {
		t.Fatalf("Command = %+v", cmd)
	}
}

func TestNormalizeExposeExternal(t *testing.T) {
	cmd, err := Normalize([]string{"--expose-external", "open", "/tmp/doc.html"})
	if err != nil {
		t.Fatalf("Normalize global expose: %v", err)
	}
	if !cmd.Expose {
		t.Fatalf("Command = %+v", cmd)
	}
	cmd, err = Normalize([]string{"server", "--expose-external"})
	if err != nil {
		t.Fatalf("Normalize server expose: %v", err)
	}
	if cmd.Name != "server" || !cmd.Expose {
		t.Fatalf("Command = %+v", cmd)
	}
	if bindHost(cmd) != "0.0.0.0" {
		t.Fatalf("bindHost = %q", bindHost(cmd))
	}
}

func TestWriteHelpIncludesNewCommandsAndFlags(t *testing.T) {
	var buf bytes.Buffer
	if err := Run([]string{"--help"}, &buf, &bytes.Buffer{}); err != nil {
		t.Fatalf("Run(--help): %v", err)
	}
	help := buf.String()
	for _, want := range []string{
		"interplan list",
		"interplan reply <file.html>",
		"interplan stop",
		"interplan playbook [id]",
		"interplan design",
		"--expose-external",
		"0.0.0.0",
		"--takeover",
		"--agent-reply <message>",
		"--agent-reply-file <path>",
		strconv.Itoa(protocol.DefaultPort),
	} {
		if !strings.Contains(help, want) {
			t.Fatalf("help output missing %q:\n%s", want, help)
		}
	}
}

func TestClientHealthV2AndV3(t *testing.T) {
	cases := []struct {
		name string
		resp protocol.HealthResponse
		want bool
	}{
		{"v2 accepted", protocol.HealthResponse{OK: true, Name: "interplan", ProtocolVersion: 2}, true},
		{"v3 accepted", protocol.HealthResponse{OK: true, Name: "interplan", ProtocolVersion: 3, PID: 123, Port: protocol.DefaultPort}, true},
		{"v1 rejected", protocol.HealthResponse{OK: true, Name: "interplan", ProtocolVersion: 1}, false},
		{"wrong name rejected", protocol.HealthResponse{OK: true, Name: "other", ProtocolVersion: 3}, false},
		{"not ok rejected", protocol.HealthResponse{OK: false, Name: "interplan", ProtocolVersion: 3}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/health" {
					http.NotFound(w, r)
					return
				}
				_ = json.NewEncoder(w).Encode(tc.resp)
			}))
			defer ts.Close()
			client := apiClient{base: ts.URL, http: ts.Client()}
			if got := client.health(); got != tc.want {
				t.Fatalf("health() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestClientIPv6JoinHostPort(t *testing.T) {
	c := newAPIClientForHost("::1", 37917)
	if c.base != "http://[::1]:37917" {
		t.Fatalf("base = %q, want %q", c.base, "http://[::1]:37917")
	}
}

func TestClientEmpty2xxBodyAndPlainTextErrors(t *testing.T) {
	t.Run("empty 200 body errors when out != nil", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		defer ts.Close()
		client := apiClient{base: ts.URL, http: ts.Client()}
		if _, _, err := client.open("/tmp/doc.html", false, ""); err == nil || !strings.Contains(err.Error(), "empty response body from server") {
			t.Fatalf("open(empty 200) err = %v, want 'empty response body from server'", err)
		}
		// Empty 200 when out == nil (agentReply) remains valid.
		if err := client.agentReply("/tmp/doc.html", "hi"); err != nil {
			t.Fatalf("agentReply(empty 200) unexpected err: %v", err)
		}
	})

	t.Run("plain-text server error propagated", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "file must exist on disk", http.StatusBadRequest)
		}))
		defer ts.Close()
		client := apiClient{base: ts.URL, http: ts.Client()}
		_, _, err := client.open("/tmp/missing.html", false, "")
		if err == nil || !strings.Contains(err.Error(), "file must exist on disk") {
			t.Fatalf("open(plain-text 400) err = %v, want 'file must exist on disk'", err)
		}
	})
}

func TestClientConcurrentPollNoTimeoutRace(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(protocol.PollResponse{
			Session: protocol.PollSessionInfo{File: "/tmp/doc.html", Status: "waiting"},
		})
	}))
	defer ts.Close()

	client := apiClient{base: ts.URL, http: ts.Client()}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		timeout := time.Duration(i*50) * time.Millisecond
		go func(d time.Duration) {
			defer wg.Done()
			if _, err := client.poll("/tmp/doc.html", d, false); err != nil {
				t.Errorf("poll(%v): %v", d, err)
			}
		}(timeout)
	}
	wg.Wait()
}

func TestClientPollTakeoverAndErrorResponses(t *testing.T) {
	var lastQuery url.Values
	var nextStatus int
	var nextBody any

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastQuery = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(nextStatus)
		_ = json.NewEncoder(w).Encode(nextBody)
	}))
	defer ts.Close()
	client := apiClient{base: ts.URL, http: ts.Client()}

	nextStatus = http.StatusOK
	nextBody = protocol.PollResponse{
		Session: protocol.PollSessionInfo{File: "/tmp/doc.html", Status: "waiting"},
	}
	if _, err := client.poll("/tmp/doc.html", 500*time.Millisecond, true); err != nil {
		t.Fatalf("poll(takeover=true): %v", err)
	}
	if lastQuery.Get("takeover") != "true" || lastQuery.Get("timeoutMs") != "500" || lastQuery.Get("file") != "/tmp/doc.html" {
		t.Fatalf("unexpected query: %v", lastQuery)
	}

	if _, err := client.poll("/tmp/doc.html", 0, false); err != nil {
		t.Fatalf("poll(takeover=false): %v", err)
	}
	if lastQuery.Get("takeover") != "" {
		t.Fatalf("expected takeover param omitted, got %v", lastQuery)
	}

	for _, tc := range []struct {
		code    string
		message string
		wantSub string
	}{
		{"LISTENER_ACTIVE", "Another poll listener is already active. Pass --takeover to replace it.", "--takeover"},
		{"LISTENER_REPLACED", "Poll listener was replaced by another caller.", "LISTENER_REPLACED"},
		{"SESSION_ENDED", "Session has already ended.", "SESSION_ENDED"},
		{"LISTENER_ACTIVE", "", "--takeover"},
	} {
		nextStatus = http.StatusConflict
		nextBody = protocol.ErrorResponse{Error: strings.ToLower(tc.code), Code: tc.code, Message: tc.message}
		_, err := client.poll("/tmp/doc.html", 0, false)
		if err == nil {
			t.Fatalf("expected error for %s", tc.code)
		}
		if !strings.Contains(err.Error(), tc.code) || !strings.Contains(err.Error(), tc.wantSub) {
			t.Fatalf("err = %q, want code %q and %q", err.Error(), tc.code, tc.wantSub)
		}
	}
}

func TestCLISendsAuthTokenOnAllControlRoutes(t *testing.T) {
	stateRoot := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateRoot)
	t.Setenv("HOME", stateRoot)
	t.Setenv("LocalAppData", stateRoot)

	htmlPath := filepath.Join(t.TempDir(), "plan.html")
	if err := os.WriteFile(htmlPath, []byte("<!doctype html><html><body>hi</body></html>"), 0o600); err != nil {
		t.Fatal(err)
	}

	const wantToken = "per-port-control-token-abc"
	var mu sync.Mutex
	seenTokens := map[string]string{}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/health" {
			_ = json.NewEncoder(w).Encode(protocol.HealthResponse{OK: true, Name: "interplan", ProtocolVersion: 3})
			return
		}
		gotTok := r.Header.Get("X-Interplan-Token")
		mu.Lock()
		seenTokens[r.Method+" "+r.URL.Path] = gotTok
		mu.Unlock()
		if gotTok != wantToken {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(protocol.ErrorResponse{
				Error:   "forbidden",
				Code:    "INVALID_TOKEN",
				Message: "missing or invalid token",
			})
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/sessions":
			_ = json.NewEncoder(w).Encode(protocol.SessionListResponse{
				Sessions: []protocol.SessionInfo{{File: htmlPath, Status: "open"}},
				NextStep: "ok",
			})
		case "POST /api/sessions":
			_ = json.NewEncoder(w).Encode(protocol.SessionResponse{
				Session:  protocol.SessionInfo{File: htmlPath, URL: "http://127.0.0.1:" + strconv.Itoa(serverPort(t, r.Host)) + "/session/abc", Status: "open"},
				NextStep: "ok",
			})
		case "GET /api/poll":
			_ = json.NewEncoder(w).Encode(protocol.PollResponse{
				Session: protocol.PollSessionInfo{File: htmlPath, Status: "waiting"},
			})
		case "POST /api/agent-reply":
			w.WriteHeader(http.StatusOK)
		case "POST /api/end":
			_ = json.NewEncoder(w).Encode(protocol.SessionResponse{
				Session: protocol.SessionInfo{File: htmlPath, Status: "ended"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	port := serverPort(t, ts.URL)

	stateFile, err := platform.StateFile()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(stateFile), 0o700); err != nil {
		t.Fatal(err)
	}
	metaPath := platform.ServerMetaPath(stateFile, port)
	metaBytes, _ := json.Marshal(protocol.ServerMetadata{PID: os.Getpid(), Port: port, Token: wantToken})
	if err := os.WriteFile(metaPath, metaBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	portArg := strconv.Itoa(port)
	if err := runWithInput([]string{"open", "--port", portArg, "--no-open", "--json", htmlPath}, nil, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatalf("open with token: %v", err)
	}
	if err := runWithInput([]string{"poll", "--port", portArg, "--json", "--timeout-ms", "50", htmlPath}, nil, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatalf("poll with token: %v", err)
	}
	if err := runWithInput([]string{"reply", "--port", portArg, "--json", htmlPath, "--agent-reply", "hello"}, nil, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatalf("reply with token: %v", err)
	}
	if err := runWithInput([]string{"end", "--port", portArg, "--json", htmlPath}, nil, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatalf("end with token: %v", err)
	}
	var listOut bytes.Buffer
	if err := runWithInput([]string{"list", "--port", portArg, "--json"}, nil, &listOut, &bytes.Buffer{}); err != nil {
		t.Fatalf("list with token: %v", err)
	}
	var listResp protocol.SessionListResponse
	if err := json.Unmarshal(listOut.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal list JSON: %v", err)
	}
	if len(listResp.Sessions) != 1 || listResp.Sessions[0].File != htmlPath {
		t.Fatalf("unexpected list response: %+v", listResp)
	}

	mu.Lock()
	defer mu.Unlock()
	for _, route := range []string{
		"POST /api/sessions",
		"GET /api/poll",
		"POST /api/agent-reply",
		"POST /api/end",
		"GET /api/sessions",
	} {
		if seenTokens[route] != wantToken {
			t.Fatalf("route %s got token %q, want %q", route, seenTokens[route], wantToken)
		}
	}

	// Verify loadServerToken refuses to leak token to a different port.
	if leaked := loadServerToken(port + 1); leaked != "" {
		t.Fatalf("loadServerToken(%d) = %q, want empty (must not leak token from port %d)", port+1, leaked, port)
	}

	// Verify backward-compatible fallback to server.json ONLY when meta.Port matches target port.
	legacyPort := port + 2
	legacyPath := filepath.Join(filepath.Dir(stateFile), "server.json")
	legacyBytes, _ := json.Marshal(protocol.ServerMetadata{PID: os.Getpid(), Port: legacyPort, Token: "legacy-token-xyz"})
	if err := os.WriteFile(legacyPath, legacyBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadServerToken(legacyPort); got != "legacy-token-xyz" {
		t.Fatalf("loadServerToken(legacyPort=%d) = %q, want %q", legacyPort, got, "legacy-token-xyz")
	}
	if got := loadServerToken(legacyPort + 1); got != "" {
		t.Fatalf("loadServerToken(mismatch=%d) = %q, want empty", legacyPort+1, got)
	}
}

func TestRunOpenRefusesUnexpectedSessionURL(t *testing.T) {
	t.Setenv("INTERPLAN_NO_OPEN", "")
	htmlPath := filepath.Join(t.TempDir(), "doc.html")
	if err := os.WriteFile(htmlPath, []byte("<html></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(protocol.HealthResponse{OK: true, Name: "interplan", ProtocolVersion: 3})
		case "/api/sessions":
			_ = json.NewEncoder(w).Encode(protocol.SessionResponse{
				Session: protocol.SessionInfo{File: htmlPath, URL: "javascript:alert(1)", Status: "open"},
			})
		}
	}))
	defer ts.Close()

	var stdout, stderr bytes.Buffer
	err := runWithInput([]string{"open", "--port", strconv.Itoa(serverPort(t, ts.URL)), "--json", htmlPath}, nil, &stdout, &stderr)
	if err != nil {
		t.Fatalf("runOpen: %v", err)
	}
	if !strings.Contains(stderr.String(), "refusing to open unexpected session URL") {
		t.Fatalf("expected refusal warning on stderr, got: %q", stderr.String())
	}
}

func TestRunListFallsBackToStoreWhenServerUnreachable(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "state.json")
	store := session.NewStore(storePath)
	htmlPath := filepath.Join(t.TempDir(), "offline.html")
	if err := os.WriteFile(htmlPath, []byte("<html></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Open(htmlPath, "http://127.0.0.1:37917/session/abc", false); err != nil {
		t.Fatal(err)
	}

	closedPort := unusedLoopbackPort(t)
	var out bytes.Buffer
	if err := runList(&out, Command{Name: "list", Port: closedPort, JSON: true}, store); err != nil {
		t.Fatalf("runList fallback: %v", err)
	}
	var resp protocol.SessionListResponse
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(resp.Sessions) != 1 || resp.Sessions[0].File != htmlPath {
		t.Fatalf("unexpected fallback list: %+v", resp)
	}
}

func TestValidateSessionURL(t *testing.T) {
	if err := validateSessionURL("http://127.0.0.1:37917/session/abc?t=xyz", "127.0.0.1", 37917); err != nil {
		t.Fatalf("valid local session URL rejected: %v", err)
	}
	if err := validateSessionURL("http://100.117.73.4:41234/session/abc?t=xyz", "100.117.73.4", 41234); err != nil {
		t.Fatalf("valid external session URL rejected: %v", err)
	}

	bad := []string{
		"file:///etc/passwd",
		"javascript:alert(1)",
		"http://evil.example:37917/session/abc",
		"http://127.0.0.1:9999/session/abc",
		"http://127.0.0.1:37917/other/abc",
		"http://127.0.0.1:37917/session/",
	}
	for _, raw := range bad {
		if err := validateSessionURL(raw, "127.0.0.1", 37917); err == nil {
			t.Fatalf("validateSessionURL(%q) = nil, want error", raw)
		}
	}
}

func TestEnsureServerPortConflictFailsImmediately(t *testing.T) {
	t.Run("non-interplan HTTP server", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "other service", http.StatusNotFound)
		}))
		defer ts.Close()
		port := serverPort(t, ts.URL)

		start := time.Now()
		err := ensureServer(Command{Port: port})
		elapsed := time.Since(start)
		if err == nil || !strings.Contains(err.Error(), "already in use") {
			t.Fatalf("ensureServer(non-interplan HTTP) err = %v, want port conflict", err)
		}
		if elapsed >= 2*time.Second {
			t.Fatalf("ensureServer took %v, expected immediate failure", elapsed)
		}
	})

	t.Run("non-HTTP raw TCP listener", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		go func() {
			for {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				_ = conn.Close()
			}
		}()
		port := ln.Addr().(*net.TCPAddr).Port

		start := time.Now()
		err = ensureServer(Command{Port: port})
		elapsed := time.Since(start)
		if err == nil || !strings.Contains(err.Error(), "already in use") {
			t.Fatalf("ensureServer(raw TCP) err = %v, want port conflict", err)
		}
		if elapsed >= 2*time.Second {
			t.Fatalf("ensureServer took %v, expected immediate failure", elapsed)
		}
	})
}

func TestIsContainerInterface(t *testing.T) {
	for _, name := range []string{"docker0", "docker_gwbridge", "br-1234abcd", "veth9a8b7c", "cni0"} {
		if !isContainerInterface(name) {
			t.Fatalf("expected %q to be treated as container interface", name)
		}
	}
	for _, name := range []string{"eth0", "en0", "wlan0", "tailscale0", "wg0"} {
		if isContainerInterface(name) {
			t.Fatalf("expected %q NOT to be treated as container interface", name)
		}
	}
}

func TestRunReplyInlineFileAndStdin(t *testing.T) {
	dir := t.TempDir()
	htmlPath := filepath.Join(dir, "plan.html")
	if err := os.WriteFile(htmlPath, []byte("<!doctype html><html><body>hi</body></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	replyPath := filepath.Join(dir, "reply.md")
	if err := os.WriteFile(replyPath, []byte("## Updated\n\n- Fixed card contrast\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	emptyPath := filepath.Join(dir, "empty.md")
	if err := os.WriteFile(emptyPath, []byte("   \n\t "), 0o600); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var received []map[string]string

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(protocol.HealthResponse{OK: true, Name: "interplan", ProtocolVersion: 3})
		case "/api/agent-reply":
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			mu.Lock()
			received = append(received, body)
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	port := serverPort(t, ts.URL)

	// 1. Inline --agent-reply (TOON)
	var toonOut bytes.Buffer
	err := runWithInput([]string{"reply", "--port", strconv.Itoa(port), htmlPath, "--agent-reply", "Applied fixes."}, nil, &toonOut, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("reply inline: %v", err)
	}
	if _, err := toon.Decode(toonOut.Bytes(), toon.WithStrictMode(true), toon.WithDecoderIndent(2)); err != nil {
		t.Fatalf("reply TOON invalid: %v\n%s", err, toonOut.String())
	}

	// 2. --agent-reply-file <path> (JSON)
	var jsonOut bytes.Buffer
	err = runWithInput([]string{"reply", "--port", strconv.Itoa(port), "--json", htmlPath, "--agent-reply-file", replyPath}, nil, &jsonOut, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("reply file: %v", err)
	}
	var resp protocol.ReplyResponse
	if err := json.Unmarshal(jsonOut.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal reply JSON: %v\n%s", err, jsonOut.String())
	}
	if resp.Reply.Status != "sent" || resp.NextStep != "Reply delivered to browser." || !strings.HasSuffix(resp.Reply.File, "plan.html") {
		t.Fatalf("unexpected ReplyResponse: %+v", resp)
	}

	// 3. --agent-reply-file - (stdin)
	var stdinOut bytes.Buffer
	err = runWithInput([]string{"reply", "--port", strconv.Itoa(port), htmlPath, "--agent-reply-file", "-"}, strings.NewReader("Reply from stdin\n"), &stdinOut, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("reply stdin: %v", err)
	}

	// 4. Empty file / empty stdin must error without hitting server
	if err := runWithInput([]string{"reply", "--port", strconv.Itoa(port), htmlPath, "--agent-reply-file", emptyPath}, nil, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
		t.Fatal("expected error for whitespace-only reply file")
	}
	if err := runWithInput([]string{"reply", "--port", strconv.Itoa(port), htmlPath, "--agent-reply-file", "-"}, strings.NewReader("  \n "), &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
		t.Fatal("expected error for whitespace-only stdin reply")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(received) != 3 {
		t.Fatalf("received %d replies, want 3: %+v", len(received), received)
	}
	if received[0]["message"] != "Applied fixes." {
		t.Fatalf("reply[0] = %+v", received[0])
	}
	if received[1]["message"] != "## Updated\n\n- Fixed card contrast" {
		t.Fatalf("reply[1] = %+v", received[1])
	}
	if received[2]["message"] != "Reply from stdin" {
		t.Fatalf("reply[2] = %+v", received[2])
	}
}

func TestRunPollWithAgentReplyFileAndTakeover(t *testing.T) {
	dir := t.TempDir()
	htmlPath := filepath.Join(dir, "doc.html")
	if err := os.WriteFile(htmlPath, []byte("<!doctype html><html><body>hi</body></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	replyPath := filepath.Join(dir, "msg.txt")
	if err := os.WriteFile(replyPath, []byte("Updated layout.\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var calls []string
	var replyMsg string
	var pollTakeover string

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(protocol.HealthResponse{OK: true, Name: "interplan", ProtocolVersion: 3})
		case "/api/agent-reply":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			calls = append(calls, "agent-reply")
			replyMsg = body["message"]
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case "/api/poll":
			mu.Lock()
			calls = append(calls, "poll")
			pollTakeover = r.URL.Query().Get("takeover")
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(protocol.PollResponse{
				Session:  protocol.PollSessionInfo{File: htmlPath, Status: "waiting"},
				NextStep: "Poll again.",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	port := serverPort(t, ts.URL)

	var out bytes.Buffer
	err := runWithInput(
		[]string{"poll", "--port", strconv.Itoa(port), "--json", "--takeover", "--agent-reply-file", replyPath, "--timeout-ms", "250", htmlPath},
		nil,
		&out,
		&bytes.Buffer{},
	)
	if err != nil {
		t.Fatalf("runWithInput(poll): %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if strings.Join(calls, ",") != "agent-reply,poll" {
		t.Fatalf("call order = %v, want [agent-reply poll]", calls)
	}
	if replyMsg != "Updated layout." {
		t.Fatalf("replyMsg = %q, want %q", replyMsg, "Updated layout.")
	}
	if pollTakeover != "true" {
		t.Fatalf("pollTakeover = %q, want true", pollTakeover)
	}
}

func TestRunStopNotRunningMissingAndUnreachable(t *testing.T) {
	dir := t.TempDir()
	missingPath := filepath.Join(dir, "server.json")

	// Missing server.json -> TOON not-running
	var toonOut bytes.Buffer
	if err := runStopWithMetaPath(&toonOut, Command{Name: "stop"}, missingPath, time.Second); err != nil {
		t.Fatalf("runStopWithMetaPath(missing TOON): %v", err)
	}
	if _, err := toon.Decode(toonOut.Bytes(), toon.WithStrictMode(true), toon.WithDecoderIndent(2)); err != nil {
		t.Fatalf("stop not-running TOON invalid: %v\n%s", err, toonOut.String())
	}

	// Missing server.json -> JSON not-running
	var jsonOut bytes.Buffer
	if err := runStopWithMetaPath(&jsonOut, Command{Name: "stop", JSON: true}, missingPath, time.Second); err != nil {
		t.Fatalf("runStopWithMetaPath(missing JSON): %v", err)
	}
	var resp protocol.StopResponse
	if err := json.Unmarshal(jsonOut.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal stop JSON: %v", err)
	}
	if resp.Server.Status != "not-running" || resp.NextStep != "No Interplan server was running." {
		t.Fatalf("unexpected StopResponse: %+v", resp)
	}

	// Unreachable port in server.json -> not-running AND stale metadata file cleaned up.
	closedPort := unusedLoopbackPort(t)
	metaBytes, _ := json.Marshal(protocol.ServerMetadata{PID: 99999, Port: closedPort, Token: "tok"})
	if err := os.WriteFile(missingPath, metaBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	jsonOut.Reset()
	if err := runStopWithMetaPath(&jsonOut, Command{Name: "stop", JSON: true}, missingPath, time.Second); err != nil {
		t.Fatalf("runStopWithMetaPath(unreachable): %v", err)
	}
	resp = protocol.StopResponse{}
	if err := json.Unmarshal(jsonOut.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal stop JSON: %v", err)
	}
	if resp.Server.Status != "not-running" {
		t.Fatalf("status = %q, want not-running", resp.Server.Status)
	}
	if _, err := os.Stat(missingPath); !os.IsNotExist(err) {
		t.Fatalf("expected stale metadata file %s to be removed, stat err = %v", missingPath, err)
	}
}

func TestRunStopStopsServerAndRemovesMetadata(t *testing.T) {
	for _, asJSON := range []bool{false, true} {
		name := "TOON"
		if asJSON {
			name = "JSON"
		}
		t.Run(name, func(t *testing.T) {
			const wantToken = "secret-test-token-123"
			var gotToken string
			var mu sync.Mutex

			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			port := ln.Addr().(*net.TCPAddr).Port

			var srv *http.Server
			mux := http.NewServeMux()
			mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(protocol.HealthResponse{
					OK:              true,
					Name:            "interplan",
					ProtocolVersion: 3,
					PID:             os.Getpid(),
					Port:            port,
				})
			})
			mux.HandleFunc("/shutdown", func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					w.WriteHeader(http.StatusMethodNotAllowed)
					return
				}
				mu.Lock()
				gotToken = r.Header.Get("X-Interplan-Token")
				mu.Unlock()
				if r.Header.Get("X-Interplan-Token") != wantToken {
					w.WriteHeader(http.StatusForbidden)
					_ = json.NewEncoder(w).Encode(protocol.ErrorResponse{
						Error:   "forbidden",
						Code:    "INVALID_TOKEN",
						Message: "invalid shutdown token",
					})
					return
				}
				w.WriteHeader(http.StatusOK)
				go func() {
					_ = srv.Shutdown(context.Background())
				}()
			})
			srv = &http.Server{Handler: mux}
			go func() { _ = srv.Serve(ln) }()
			defer srv.Close()

			metaPath := filepath.Join(t.TempDir(), "server.json")
			metaBytes, _ := json.Marshal(protocol.ServerMetadata{
				PID:       os.Getpid(),
				Port:      port,
				Token:     wantToken,
				StartedAt: time.Now().UTC(),
			})
			if err := os.WriteFile(metaPath, metaBytes, 0o600); err != nil {
				t.Fatal(err)
			}

			var out bytes.Buffer
			if err := runStopWithMetaPath(&out, Command{Name: "stop", JSON: asJSON}, metaPath, 3*time.Second); err != nil {
				t.Fatalf("runStopWithMetaPath: %v", err)
			}

			mu.Lock()
			tok := gotToken
			mu.Unlock()
			if tok != wantToken {
				t.Fatalf("shutdown token = %q, want %q", tok, wantToken)
			}

			if _, err := os.Stat(metaPath); !os.IsNotExist(err) {
				t.Fatalf("expected %s to be removed, stat err = %v", metaPath, err)
			}

			if asJSON {
				var resp protocol.StopResponse
				if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
					t.Fatalf("unmarshal stop JSON: %v\n%s", err, out.String())
				}
				if resp.Server.Status != "stopped" || resp.Server.Port != port || resp.NextStep != "Interplan server stopped." {
					t.Fatalf("unexpected StopResponse: %+v", resp)
				}
			} else {
				if _, err := toon.Decode(out.Bytes(), toon.WithStrictMode(true), toon.WithDecoderIndent(2)); err != nil {
					t.Fatalf("stop TOON invalid: %v\n%s", err, out.String())
				}
				if !strings.Contains(out.String(), "stopped") || !strings.Contains(out.String(), strconv.Itoa(port)) {
					t.Fatalf("unexpected stop TOON:\n%s", out.String())
				}
			}
		})
	}
}

func TestRunStopRejectsNonInterplanBadTokenAndRefusesTokenLeakAcrossPorts(t *testing.T) {
	// 1. Non-interplan server on port -> error, no /shutdown call
	shutdownCalled := false
	nonInterplan := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(protocol.HealthResponse{OK: true, Name: "other-app", ProtocolVersion: 3})
		case "/shutdown":
			shutdownCalled = true
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer nonInterplan.Close()

	metaPath := filepath.Join(t.TempDir(), "server.json")
	metaBytes, _ := json.Marshal(protocol.ServerMetadata{Port: serverPort(t, nonInterplan.URL), Token: "tok"})
	if err := os.WriteFile(metaPath, metaBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runStopWithMetaPath(&bytes.Buffer{}, Command{Name: "stop"}, metaPath, time.Second); err == nil {
		t.Fatal("expected error for non-interplan server")
	}
	if shutdownCalled {
		t.Fatal("must not call /shutdown on non-interplan server")
	}

	// 2. Bad token -> 403 error, preserves server.json
	badTokSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(protocol.HealthResponse{OK: true, Name: "interplan", ProtocolVersion: 3})
		case "/shutdown":
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(protocol.ErrorResponse{Error: "forbidden", Code: "INVALID_TOKEN", Message: "token mismatch"})
		}
	}))
	defer badTokSrv.Close()
	metaBytes, _ = json.Marshal(protocol.ServerMetadata{Port: serverPort(t, badTokSrv.URL), Token: "wrong"})
	if err := os.WriteFile(metaPath, metaBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	err := runStopWithMetaPath(&bytes.Buffer{}, Command{Name: "stop"}, metaPath, time.Second)
	if err == nil || !strings.Contains(err.Error(), "INVALID_TOKEN") {
		t.Fatalf("expected INVALID_TOKEN error, got %v", err)
	}
	if _, err := os.Stat(metaPath); err != nil {
		t.Fatalf("expected server.json to remain on failed shutdown: %v", err)
	}

	// 3. Explicit --port different from meta.Port MUST refuse to leak meta.Token and preserve server.json.
	var mu sync.Mutex
	leakedShutdown := false
	leakedToken := ""
	otherSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(protocol.HealthResponse{OK: true, Name: "interplan", ProtocolVersion: 3})
		case "/shutdown":
			mu.Lock()
			leakedShutdown = true
			leakedToken = r.Header.Get("X-Interplan-Token")
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer otherSrv.Close()
	overridePort := serverPort(t, otherSrv.URL)

	metaBytes, _ = json.Marshal(protocol.ServerMetadata{Port: overridePort + 1, Token: "secret-from-other-port"})
	if err := os.WriteFile(metaPath, metaBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	err = runStopWithMetaPath(&bytes.Buffer{}, Command{Name: "stop", Port: overridePort, PortSet: true}, metaPath, 3*time.Second)
	if err == nil {
		t.Fatal("expected error when --port does not match metadata port and has no per-port metadata file")
	}
	mu.Lock()
	didLeak := leakedShutdown
	tok := leakedToken
	mu.Unlock()
	if didLeak || tok != "" {
		t.Fatalf("M1 token leak! /shutdown was called=%v with token=%q on port %d", didLeak, tok, overridePort)
	}
	if _, err := os.Stat(metaPath); err != nil {
		t.Fatalf("expected server.json for different port to remain: %v", err)
	}
}

func serverPort(t *testing.T, rawURL string) int {
	t.Helper()
	if !strings.Contains(rawURL, "://") {
		rawURL = "http://" + rawURL
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	p, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func unusedLoopbackPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}
