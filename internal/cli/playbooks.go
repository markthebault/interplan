package cli

import (
	"fmt"

	"github.com/markthebault/interplan/internal/protocol"
)

var builtinPlaybooks = []protocol.Playbook{
	{
		ID:      "diagram",
		Title:   "Diagram Artifact",
		Purpose: "Architecture, flows, state machines, embedded draw.io (default), Mermaid, and SVG node annotation guidance.",
		UseWhen: "Visualizing architectures, pipelines, data flows, state machines, or sequence diagrams.",
		Checks: []protocol.PlaybookCheck{
			{ID: "structure", Instruction: "Prefer embedded draw.io (<div class=\"interplan-drawio\" data-interplan-drawio=\"<id>\" data-title=\"...\"><script type=\"application/xml\"><mxfile>...</mxfile></script></div>) as the default diagram format instead of CSS card boxes or hand-coded SVG, so reviewers get offline SVG rendering, zoom, multi-page tabs, per-node annotations, and live Edit in draw.io."},
			{ID: "drawio", Instruction: "Embed draw.io diagrams directly in HTML using <div class=\"interplan-drawio\" data-interplan-drawio=\"<id>\" data-title=\"...\"><script type=\"application/xml\"><mxfile>...</mxfile></script></div>, standard <div class=\"mxgraph\" data-mxgraph='{\"xml\":\"...\"}'></div>, or a sibling file via data-drawio-src=\"diagram.drawio\". Use varied mxCell shapes (rounded=1, rhombus, shape=cylinder3, shape=cloud, shape=hexagon, swimlane, note) and labeled directional edges (edgeStyle=orthogonalEdgeStyle;endArrow=classic)."},
			{ID: "icons", Instruction: "For cloud (AWS, GCP, Azure), Kubernetes, or other domains with strong draw.io icon library support, use official draw.io third-party icon stencils and group containers as much as possible (e.g. mxgraph.aws4.resourceIcon / mxgraph.aws4.group, mxgraph.gcp2.*, mxgraph.azure.*, mxgraph.kubernetes.*, or shape=image with data:image/svg+xml) instead of generic boxes."},
			{ID: "labels", Instruction: "Use stable node/cell IDs and human-readable labels."},
			{ID: "anchors", Instruction: "Add data-review-id=\"<id>\" (or data-interplan-drawio=\"<id>\") to diagram containers for stable element annotations."},
			{ID: "legibility", Instruction: "Keep diagram text legible at 100% zoom without clipping."},
		},
	},
	{
		ID:      "table",
		Title:   "Table Artifact",
		Purpose: "Structured matrices, datasets, and cell-level review guidance.",
		UseWhen: "Comparing multi-attribute rows, inventories, schemas, or matrices.",
		Checks: []protocol.PlaybookCheck{
			{ID: "headers", Instruction: "Use semantic <thead>/<th scope=\"col\"> and <th scope=\"row\"> headers so cell annotations resolve row and column context."},
			{ID: "sticky", Instruction: "Use sticky headers for long tables and avoid unexpected horizontal overflow."},
			{ID: "density", Instruction: "Keep cell text concise and use expandable <details> for long content."},
			{ID: "summary", Instruction: "Include summary counts or key totals above the table when relevant."},
		},
	},
	{
		ID:      "comparison",
		Title:   "Comparison Artifact",
		Purpose: "Option analysis, before/after tradeoffs, and decision review guidance.",
		UseWhen: "Evaluating alternatives, architectural options, or before/after proposals.",
		Checks: []protocol.PlaybookCheck{
			{ID: "framing", Instruction: "Show current state, proposed state, tradeoffs, and a clear recommendation."},
			{ID: "alignment", Instruction: "Use consistent row structure and criteria across options."},
			{ID: "signals", Instruction: "Highlight differences with labels or badges, not color alone."},
			{ID: "decision", Instruction: "Use data-interplan-question or data-interplan-action controls when asking the reviewer to decide."},
		},
	},
	{
		ID:      "plan",
		Title:   "Implementation Plan Artifact",
		Purpose: "Phased rollout plans, milestones, risks, and revision tracking guidance.",
		UseWhen: "Reviewing implementation plans, RFCs, roadmaps, or migration specs.",
		Checks: []protocol.PlaybookCheck{
			{ID: "structure", Instruction: "Include phases, dependencies, risks, and concrete acceptance criteria."},
			{ID: "actions", Instruction: "Make next actions and ownership explicit."},
			{ID: "status", Instruction: "Separate completed work from remaining work clearly."},
			{ID: "revisions", Instruction: "For multi-round updates, add <script type=\"application/json\" data-interplan-revisions> and tag changed blocks with data-interplan-revision=\"<id>\"."},
		},
	},
	{
		ID:      "code",
		Title:   "Code Review Artifact",
		Purpose: "Code walkthroughs, diffs, API contracts, and file-referenced review guidance.",
		UseWhen: "Walking through diffs, refactors, API signatures, or complex logic.",
		Checks: []protocol.PlaybookCheck{
			{ID: "references", Instruction: "Reference exact file paths, symbol names, and functions clearly."},
			{ID: "contrast", Instruction: "Show before/after behavior and explain why each change matters."},
			{ID: "overflow", Instruction: "Keep code blocks horizontally scrollable only when intentional (overflow-x: auto)."},
			{ID: "anchors", Instruction: "Add data-review-id attributes to key sections for stable element annotations."},
		},
	},
	{
		ID:      "input",
		Title:   "Interactive Input Artifact",
		Purpose: "Forms, reversible choices, and explicit decision controls for structured feedback.",
		UseWhen: "Collecting structured answers, preferences, approvals, or parameter choices.",
		Checks: []protocol.PlaybookCheck{
			{ID: "explore", Instruction: "Set data-interplan-annotate=\"off\" on <html> so interactive form controls work immediately in Explore mode."},
			{ID: "labels", Instruction: "Use labels (<label>, aria-label, or placeholder) for every control."},
			{ID: "keys", Instruction: "Add stable name or data-interplan-queue-key attributes for deduplicated delivery."},
			{ID: "questions", Instruction: "Use data-interplan-question=\"<key>\" for reversible choices where only the latest value should be sent."},
			{ID: "actions", Instruction: "Use data-interplan-action=\"<id>\" (with optional data-interplan-prompt or data-interplan-send=\"true\") for explicit decision buttons."},
		},
	},
	{
		ID:      "slides",
		Title:   "Slide Deck Artifact",
		Purpose: "Executive briefings, visual proposals, and slide-by-slide review guidance.",
		UseWhen: "Presenting high-level proposals, demos, or milestone summaries.",
		Checks: []protocol.PlaybookCheck{
			{ID: "focus", Instruction: "Use one primary idea per slide with clear visual hierarchy."},
			{ID: "readability", Instruction: "Keep text large and unclipped at standard desktop viewports."},
			{ID: "numbers", Instruction: "Include slide numbers and section titles."},
			{ID: "anchors", Instruction: "Tag each slide container with data-review-id=\"slide-N\" for crisp annotations."},
		},
	},
}

func listPlaybooks() protocol.PlaybookListResponse {
	summaries := make([]protocol.PlaybookSummary, 0, len(builtinPlaybooks))
	for _, pb := range builtinPlaybooks {
		summaries = append(summaries, protocol.PlaybookSummary{
			ID:      pb.ID,
			Title:   pb.Title,
			UseWhen: pb.UseWhen,
		})
	}
	return protocol.PlaybookListResponse{
		Playbooks: summaries,
		NextStep:  "Run interplan playbook <id> for detailed checks.",
	}
}

func getPlaybook(id string) (protocol.PlaybookResponse, error) {
	for _, pb := range builtinPlaybooks {
		if pb.ID == id {
			checks := make([]protocol.PlaybookCheck, len(pb.Checks))
			copy(checks, pb.Checks)
			pb.Checks = checks
			return protocol.PlaybookResponse{
				Playbook: pb,
				NextStep: "Write the HTML artifact, then run interplan <file>.",
			}, nil
		}
	}
	return protocol.PlaybookResponse{}, fmt.Errorf("unknown playbook %q", id)
}

func getDesignGuidance() protocol.DesignResponse {
	return protocol.DesignResponse{
		Design: protocol.DesignInfo{
			Priority: []string{"user-request", "project-system", "interplan-fallback"},
			Fallback: protocol.DesignFallback{
				Layout:     "Use dense, readable artifact layouts with restrained styling and zero unintended horizontal overflow.",
				Typography: "Use system fonts, readable sizes (14-16px body), clear hierarchy, and no viewport-scaled text.",
				Color:      "Use accessible contrast, neutral surfaces, restrained accents, and avoid single-hue monotony.",
			},
			Snippets: []protocol.DesignSnippet{
				{
					Name:        "revisions-legend",
					Description: "Opt-in revision metadata and tagged block for the browser Revisions popover (up to 6 entries).",
					Markup:      "<script type=\"application/json\" data-interplan-revisions>[{\"id\":\"r1\",\"label\":\"Round 1\",\"timestamp\":\"2026-01-01T12:00:00Z\",\"summary\":\"Updated rollout phases\"}]</script>\n<section data-interplan-revision=\"r1\">Updated content</section>",
				},
				{
					Name:        "explore-default",
					Description: "Start the review UI in Explore mode instead of Annotate mode for interactive artifacts.",
					Markup:      "<html lang=\"en\" data-interplan-annotate=\"off\">",
				},
				{
					Name:        "action-button",
					Description: "Queue a structured decision on click without opening an annotation modal.",
					Markup:      "<button type=\"button\" data-interplan-action=\"confirm-priority\" data-interplan-prompt=\"User confirmed priority.\">Confirm priority</button>",
				},
				{
					Name:        "drawio-diagram",
					Description: "Embed a draw.io diagram directly in HTML (rendered offline as interactive SVG with per-cell annotations and Edit in draw.io).",
					Markup:      "<div class=\"interplan-drawio\" data-interplan-drawio=\"arch-overview\" data-title=\"System Architecture\">\n  <script type=\"application/xml\">\n    <mxfile><diagram name=\"Overview\"><mxGraphModel><root><mxCell id=\"0\"/><mxCell id=\"1\" parent=\"0\"/><mxCell id=\"client\" value=\"Client\" style=\"rounded=1;whiteSpace=wrap;html=1;fillColor=#dae8fc;strokeColor=#6c8ebf;\" vertex=\"1\" parent=\"1\"><mxGeometry x=\"40\" y=\"60\" width=\"130\" height=\"56\" as=\"geometry\"/></mxCell><mxCell id=\"api\" value=\"API Server\" style=\"rounded=1;whiteSpace=wrap;html=1;fillColor=#d5e8d4;strokeColor=#82b366;\" vertex=\"1\" parent=\"1\"><mxGeometry x=\"250\" y=\"60\" width=\"140\" height=\"56\" as=\"geometry\"/></mxCell><mxCell id=\"e1\" value=\"HTTPS\" style=\"edgeStyle=orthogonalEdgeStyle;endArrow=classic;html=1;\" edge=\"1\" parent=\"1\" source=\"client\" target=\"api\"><mxGeometry relative=\"1\" as=\"geometry\"/></mxCell></root></mxGraphModel></diagram></mxfile>\n  </script>\n</div>",
				},
			},
		},
		NextStep: "Apply this guidance before opening review.",
	}
}
