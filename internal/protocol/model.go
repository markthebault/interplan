package protocol

import "time"

type SessionResponse struct {
	Session  SessionInfo `json:"session" toon:"session"`
	NextStep string      `json:"next_step,omitempty" toon:"next_step,omitempty"`
}

type SessionRequest struct {
	File       string `json:"file"`
	Reopen     bool   `json:"reopen"`
	PublicHost string `json:"public_host,omitempty"`
}

type PollResponse struct {
	Session     PollSessionInfo `json:"session" toon:"session"`
	DOMSnapshot string          `json:"dom_snapshot,omitempty" toon:"dom_snapshot,omitempty"`
	Prompts     []Prompt        `json:"prompts,omitempty" toon:"prompts,omitempty"`
	Layout      []LayoutWarning `json:"layout_warnings,omitempty" toon:"layout_warnings,omitempty"`
	NextStep    string          `json:"next_step,omitempty" toon:"next_step,omitempty"`
}

type SessionListResponse struct {
	Sessions []SessionInfo `json:"sessions" toon:"sessions"`
	NextStep string        `json:"next_step" toon:"next_step"`
}

type SessionInfo struct {
	File   string `json:"file" toon:"file"`
	URL    string `json:"url,omitempty" toon:"url,omitempty"`
	Status string `json:"status" toon:"status"`
}

type PollSessionInfo struct {
	File         string `json:"file" toon:"file"`
	Status       string `json:"status" toon:"status"`
	SessionEnded bool   `json:"session_ended" toon:"session_ended"`
	EndedBy      string `json:"ended_by,omitempty" toon:"ended_by,omitempty"`
}

type Attachment struct {
	ID       string `json:"id" toon:"id"`
	Path     string `json:"path" toon:"path"`
	URL      string `json:"url,omitempty" toon:"url,omitempty"`
	MimeType string `json:"mime_type" toon:"mime_type"`
	Filename string `json:"filename,omitempty" toon:"filename,omitempty"`
	Bytes    int64  `json:"bytes" toon:"bytes"`
	Width    int    `json:"width,omitempty" toon:"width,omitempty"`
	Height   int    `json:"height,omitempty" toon:"height,omitempty"`
}

type Prompt struct {
	UID         string         `json:"uid,omitempty" toon:"uid,omitempty"`
	Tag         string         `json:"tag" toon:"tag"`
	Prompt      string         `json:"prompt" toon:"prompt"`
	Text        string         `json:"text,omitempty" toon:"text,omitempty"`
	Selector    string         `json:"selector,omitempty" toon:"selector,omitempty"`
	QueueKey    string         `json:"queue_key,omitempty" toon:"queue_key,omitempty"`
	Target      map[string]any `json:"target,omitempty" toon:"target,omitempty"`
	Value       any            `json:"value,omitempty" toon:"value,omitempty"`
	Attachments []Attachment   `json:"attachments,omitempty" toon:"attachments,omitempty"`
}

type LayoutWarning struct {
	Key        string         `json:"key" toon:"key"`
	Kind       string         `json:"kind,omitempty" toon:"kind,omitempty"`
	Severity   string         `json:"severity,omitempty" toon:"severity,omitempty"`
	Message    string         `json:"message" toon:"message"`
	Selector   string         `json:"selector,omitempty" toon:"selector,omitempty"`
	OverflowPx int            `json:"overflow_px,omitempty" toon:"overflow_px,omitempty"`
	Viewport   map[string]any `json:"viewport,omitempty" toon:"viewport,omitempty"`
	Box        map[string]any `json:"box,omitempty" toon:"box,omitempty"`
	Persistent bool           `json:"persistent,omitempty" toon:"persistent,omitempty"`
}

type HealthResponse struct {
	OK              bool   `json:"ok"`
	Name            string `json:"name"`
	ProtocolVersion int    `json:"protocol_version"`
	PID             int    `json:"pid,omitempty"`
	Port            int    `json:"port,omitempty"`
}

type ServerMetadata struct {
	PID       int       `json:"pid"`
	Port      int       `json:"port"`
	Token     string    `json:"token"`
	StartedAt time.Time `json:"started_at"`
	Binary    string    `json:"binary"`
}

type ChatEntry struct {
	ID          string         `json:"id,omitempty"`
	Role        string         `json:"role"`
	Tag         string         `json:"tag,omitempty"`
	Message     string         `json:"message"`
	Text        string         `json:"text,omitempty"`
	Selector    string         `json:"selector,omitempty"`
	Target      map[string]any `json:"target,omitempty"`
	Attachments []Attachment   `json:"attachments,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
	SeenAt      *time.Time     `json:"seen_at,omitempty"`
	WorkingAt   *time.Time     `json:"working_at,omitempty"`
	DoneAt      *time.Time     `json:"done_at,omitempty"`
}

const DefaultPort = 37917

type ChatResponse struct {
	Chat            []ChatEntry `json:"chat"`
	Presence        string      `json:"presence"`
	SessionEnded    bool        `json:"session_ended"`
	EndedBy         string      `json:"ended_by,omitempty"`
	ArtifactVersion string      `json:"artifact_version,omitempty"`
}

type ErrorResponse struct {
	Error   string `json:"error" toon:"error"`
	Code    string `json:"code,omitempty" toon:"code,omitempty"`
	Message string `json:"message,omitempty" toon:"message,omitempty"`
}

type ReplyResponse struct {
	Reply    ReplyInfo `json:"reply" toon:"reply"`
	NextStep string    `json:"next_step" toon:"next_step"`
}

type ReplyInfo struct {
	File   string `json:"file" toon:"file"`
	Status string `json:"status" toon:"status"`
}

type StopResponse struct {
	Server   ServerStatus `json:"server" toon:"server"`
	NextStep string       `json:"next_step" toon:"next_step"`
}

type ServerStatus struct {
	Status string `json:"status" toon:"status"`
	Port   int    `json:"port,omitempty" toon:"port,omitempty"`
}

type PlaybookCheck struct {
	ID          string `json:"id" toon:"id"`
	Instruction string `json:"instruction" toon:"instruction"`
}

type Playbook struct {
	ID      string          `json:"id" toon:"id"`
	Title   string          `json:"title" toon:"title"`
	Purpose string          `json:"purpose" toon:"purpose"`
	UseWhen string          `json:"use_when,omitempty" toon:"use_when,omitempty"`
	Checks  []PlaybookCheck `json:"checks" toon:"checks"`
}

type PlaybookResponse struct {
	Playbook Playbook `json:"playbook" toon:"playbook"`
	NextStep string   `json:"next_step" toon:"next_step"`
}

type PlaybookSummary struct {
	ID      string `json:"id" toon:"id"`
	Title   string `json:"title" toon:"title"`
	UseWhen string `json:"use_when" toon:"use_when"`
}

type PlaybookListResponse struct {
	Playbooks []PlaybookSummary `json:"playbooks" toon:"playbooks"`
	NextStep  string            `json:"next_step" toon:"next_step"`
}

type DesignFallback struct {
	Layout     string `json:"layout" toon:"layout"`
	Typography string `json:"typography" toon:"typography"`
	Color      string `json:"color" toon:"color"`
}

type DesignSnippet struct {
	Name        string `json:"name" toon:"name"`
	Description string `json:"description" toon:"description"`
	Markup      string `json:"markup" toon:"markup"`
}

type DesignInfo struct {
	Priority []string        `json:"priority" toon:"priority"`
	Fallback DesignFallback  `json:"fallback" toon:"fallback"`
	Snippets []DesignSnippet `json:"snippets,omitempty" toon:"snippets,omitempty"`
}

type DesignResponse struct {
	Design   DesignInfo `json:"design" toon:"design"`
	NextStep string     `json:"next_step" toon:"next_step"`
}
