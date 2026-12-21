package cli

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/markthebault/interplan/internal/protocol"
	toon "github.com/toon-format/toon-go"
)

func TestWriteOutputDefaultIsDecodableTOON(t *testing.T) {
	var buf bytes.Buffer
	err := writeOutput(&buf, protocol.PollResponse{
		Session: protocol.PollSessionInfo{
			File:         "/tmp/doc.html",
			Status:       "feedback",
			SessionEnded: true,
			EndedBy:      "user",
		},
		DOMSnapshot: "h1 Draft",
		Prompts:     []protocol.Prompt{{Tag: "message", Prompt: "Change the title."}},
		NextStep:    "Apply final feedback, stop polling, do not reopen.",
	}, false)
	if err != nil {
		t.Fatalf("writeOutput: %v", err)
	}
	if buf.Len() == 0 || buf.Bytes()[buf.Len()-1] != '\n' {
		t.Fatalf("expected trailing newline in TOON output")
	}
	if _, err := toon.Decode(buf.Bytes(), toon.WithStrictMode(true), toon.WithDecoderIndent(2)); err != nil {
		t.Fatalf("default output is not strict TOON: %v\n%s", err, buf.String())
	}
}

func TestWriteOutputJSON(t *testing.T) {
	var buf bytes.Buffer
	in := protocol.ReplyResponse{
		Reply:    protocol.ReplyInfo{File: "/tmp/doc.html", Status: "sent"},
		NextStep: "Reply delivered to browser.",
	}
	if err := writeOutput(&buf, in, true); err != nil {
		t.Fatalf("writeOutput(json): %v", err)
	}
	if buf.Len() == 0 || buf.Bytes()[buf.Len()-1] != '\n' {
		t.Fatalf("expected trailing newline in JSON output")
	}
	var out protocol.ReplyResponse
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if out != in {
		t.Fatalf("got %+v, want %+v", out, in)
	}
}
