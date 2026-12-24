package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/markthebault/interplan/internal/protocol"
	toon "github.com/toon-format/toon-go"
)

func TestPlaybookListTOONAndJSON(t *testing.T) {
	expectedIDs := []string{"diagram", "table", "comparison", "plan", "code", "input", "slides"}

	var toonBuf bytes.Buffer
	if err := Run([]string{"playbook"}, &toonBuf, &bytes.Buffer{}); err != nil {
		t.Fatalf("Run(playbook): %v", err)
	}
	if _, err := toon.Decode(toonBuf.Bytes(), toon.WithStrictMode(true), toon.WithDecoderIndent(2)); err != nil {
		t.Fatalf("playbook list output is not strict TOON: %v\n%s", err, toonBuf.String())
	}

	var jsonBuf bytes.Buffer
	if err := Run([]string{"playbook", "--json"}, &jsonBuf, &bytes.Buffer{}); err != nil {
		t.Fatalf("Run(playbook --json): %v", err)
	}
	var resp protocol.PlaybookListResponse
	if err := json.Unmarshal(jsonBuf.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal playbook list JSON: %v\n%s", err, jsonBuf.String())
	}
	if len(resp.Playbooks) != len(expectedIDs) {
		t.Fatalf("len(Playbooks) = %d, want %d", len(resp.Playbooks), len(expectedIDs))
	}
	for i, wantID := range expectedIDs {
		got := resp.Playbooks[i]
		if got.ID != wantID {
			t.Fatalf("Playbooks[%d].ID = %q, want %q", i, got.ID, wantID)
		}
		if strings.TrimSpace(got.Title) == "" || strings.TrimSpace(got.UseWhen) == "" {
			t.Fatalf("Playbooks[%d] missing title or use_when: %+v", i, got)
		}
	}
	if strings.TrimSpace(resp.NextStep) == "" {
		t.Fatalf("expected non-empty NextStep")
	}
}

func TestPlaybookAllIDsTOONAndJSON(t *testing.T) {
	expectedTokens := map[string]string{
		"diagram":    "data-review-id",
		"table":      "<thead>",
		"comparison": "data-interplan-question",
		"plan":       "data-interplan-revisions",
		"code":       "data-review-id",
		"input":      "data-interplan-action",
		"slides":     "slide",
	}
	ids := []string{"diagram", "table", "comparison", "plan", "code", "input", "slides"}

	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			var toonBuf bytes.Buffer
			if err := Run([]string{"playbook", id}, &toonBuf, &bytes.Buffer{}); err != nil {
				t.Fatalf("Run(playbook %s): %v", id, err)
			}
			if _, err := toon.Decode(toonBuf.Bytes(), toon.WithStrictMode(true), toon.WithDecoderIndent(2)); err != nil {
				t.Fatalf("playbook %s output is not strict TOON: %v\n%s", id, err, toonBuf.String())
			}

			var jsonBuf bytes.Buffer
			if err := Run([]string{"playbook", id, "--json"}, &jsonBuf, &bytes.Buffer{}); err != nil {
				t.Fatalf("Run(playbook %s --json): %v", id, err)
			}
			var resp protocol.PlaybookResponse
			if err := json.Unmarshal(jsonBuf.Bytes(), &resp); err != nil {
				t.Fatalf("unmarshal playbook %s JSON: %v\n%s", id, err, jsonBuf.String())
			}
			if resp.Playbook.ID != id {
				t.Fatalf("Playbook.ID = %q, want %q", resp.Playbook.ID, id)
			}
			if resp.Playbook.Title == "" || resp.Playbook.Purpose == "" || len(resp.Playbook.Checks) == 0 {
				t.Fatalf("Playbook %s missing core fields: %+v", id, resp.Playbook)
			}
			if resp.NextStep == "" {
				t.Fatalf("Playbook %s missing NextStep", id)
			}
			var allChecks strings.Builder
			for _, c := range resp.Playbook.Checks {
				allChecks.WriteString(c.ID)
				allChecks.WriteString(" ")
				allChecks.WriteString(c.Instruction)
				allChecks.WriteString("\n")
			}
			if strings.Contains(allChecks.String(), "data-interplan-diagram") {
				t.Fatalf("Playbook %s must not reference unimplemented data-interplan-diagram:\n%s", id, allChecks.String())
			}
			if wantToken := expectedTokens[id]; !strings.Contains(allChecks.String(), wantToken) {
				t.Fatalf("Playbook %s checks missing expected guidance token %q:\n%s", id, wantToken, allChecks.String())
			}
		})
	}
}

func TestPlaybookInputIncludesExploreModeGuidance(t *testing.T) {
	pb, err := getPlaybook("input")
	if err != nil {
		t.Fatalf("getPlaybook(input): %v", err)
	}
	var joined strings.Builder
	for _, c := range pb.Playbook.Checks {
		joined.WriteString(c.Instruction)
		joined.WriteByte('\n')
	}
	text := joined.String()
	for _, want := range []string{
		`data-interplan-annotate="off"`,
		"data-interplan-queue-key",
		"data-interplan-question",
		"data-interplan-action",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("input playbook missing %q:\n%s", want, text)
		}
	}
}

func TestPlaybookUnknownID(t *testing.T) {
	err := Run([]string{"playbook", "does-not-exist"}, &bytes.Buffer{}, &bytes.Buffer{})
	if err == nil {
		t.Fatal("expected error for unknown playbook")
	}
	want := `unknown playbook "does-not-exist"`
	if err.Error() != want {
		t.Fatalf("error = %q, want %q", err.Error(), want)
	}
}

func TestDesignGuidanceTOONAndJSON(t *testing.T) {
	var toonBuf bytes.Buffer
	if err := Run([]string{"design"}, &toonBuf, &bytes.Buffer{}); err != nil {
		t.Fatalf("Run(design): %v", err)
	}
	if _, err := toon.Decode(toonBuf.Bytes(), toon.WithStrictMode(true), toon.WithDecoderIndent(2)); err != nil {
		t.Fatalf("design output is not strict TOON: %v\n%s", err, toonBuf.String())
	}

	var jsonBuf bytes.Buffer
	if err := Run([]string{"design", "--json"}, &jsonBuf, &bytes.Buffer{}); err != nil {
		t.Fatalf("Run(design --json): %v", err)
	}
	var resp protocol.DesignResponse
	if err := json.Unmarshal(jsonBuf.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal design JSON: %v\n%s", err, jsonBuf.String())
	}

	wantPriority := []string{"user-request", "project-system", "interplan-fallback"}
	if len(resp.Design.Priority) != len(wantPriority) {
		t.Fatalf("Priority = %v, want %v", resp.Design.Priority, wantPriority)
	}
	for i := range wantPriority {
		if resp.Design.Priority[i] != wantPriority[i] {
			t.Fatalf("Priority[%d] = %q, want %q", i, resp.Design.Priority[i], wantPriority[i])
		}
	}
	if resp.Design.Fallback.Layout == "" || resp.Design.Fallback.Typography == "" || resp.Design.Fallback.Color == "" {
		t.Fatalf("Fallback incomplete: %+v", resp.Design.Fallback)
	}
	snippets := map[string]protocol.DesignSnippet{}
	for _, s := range resp.Design.Snippets {
		snippets[s.Name] = s
	}
	for _, name := range []string{"revisions-legend", "explore-default", "action-button", "drawio-diagram"} {
		s, ok := snippets[name]
		if !ok {
			t.Fatalf("missing design snippet %q", name)
		}
		if s.Description == "" || s.Markup == "" {
			t.Fatalf("design snippet %q incomplete: %+v", name, s)
		}
	}
	if !strings.Contains(snippets["revisions-legend"].Markup, "data-interplan-revisions") {
		t.Fatalf("revisions-legend snippet missing data-interplan-revisions: %s", snippets["revisions-legend"].Markup)
	}
	if !strings.Contains(snippets["explore-default"].Markup, `data-interplan-annotate="off"`) {
		t.Fatalf("explore-default snippet missing data-interplan-annotate: %s", snippets["explore-default"].Markup)
	}
	if !strings.Contains(snippets["action-button"].Markup, "data-interplan-action") {
		t.Fatalf("action-button snippet missing data-interplan-action: %s", snippets["action-button"].Markup)
	}
	if !strings.Contains(snippets["drawio-diagram"].Markup, "data-interplan-drawio") || !strings.Contains(snippets["drawio-diagram"].Markup, "<mxfile>") {
		t.Fatalf("drawio-diagram snippet missing draw.io markup: %s", snippets["drawio-diagram"].Markup)
	}
	if resp.NextStep == "" {
		t.Fatalf("expected non-empty NextStep")
	}
}
