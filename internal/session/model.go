package session

import (
	"time"

	"github.com/markthebault/interplan/internal/protocol"
)

type State struct {
	Sessions map[string]*Session `json:"sessions"`
}

type Session struct {
	Key                        string                   `json:"key"`
	File                       string                   `json:"file"`
	URL                        string                   `json:"url"`
	Status                     string                   `json:"status"`
	EndedBy                    string                   `json:"ended_by"`
	PendingPrompts             int                      `json:"pending_prompts"`
	Prompts                    []protocol.Prompt        `json:"prompts"`
	LayoutWarnings             []protocol.LayoutWarning `json:"layout_warnings"`
	DeliveredLayoutWarningKeys []string                 `json:"delivered_layout_warning_keys"`
	DOMSnapshot                string                   `json:"dom_snapshot"`
	Chat                       []ChatMessage            `json:"chat"`
	UpdatedAt                  time.Time                `json:"updated_at"`
}

type ChatMessage struct {
	ID          string                `json:"id,omitempty"`
	Role        string                `json:"role"`
	Tag         string                `json:"tag,omitempty"`
	Message     string                `json:"message"`
	Text        string                `json:"text,omitempty"`
	Selector    string                `json:"selector,omitempty"`
	Target      map[string]any        `json:"target,omitempty"`
	Attachments []protocol.Attachment `json:"attachments,omitempty"`
	At          time.Time             `json:"at"`
	SeenAt      *time.Time            `json:"seen_at,omitempty"`
	WorkingAt   *time.Time            `json:"working_at,omitempty"`
	DoneAt      *time.Time            `json:"done_at,omitempty"`
}

type PromptPost struct {
	Prompts     []protocol.Prompt `json:"prompts"`
	DOMSnapshot string            `json:"domSnapshot"`
	EndSession  bool              `json:"endSession"`
}

type LayoutWarningPost struct {
	Warnings []protocol.LayoutWarning `json:"warnings"`
}
