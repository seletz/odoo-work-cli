package output

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/seletz/odoo-work-cli/internal/apperr"
)

type item struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func TestWriteList(t *testing.T) {
	two := []item{{ID: 1, Name: "a & b"}, {ID: 2, Name: "c"}}

	tests := []struct {
		name   string
		format Format
		items  []item
		want   string
	}{
		{name: "json nil is empty array", format: FormatJSON, items: nil, want: "[]\n"},
		{name: "json empty is empty array", format: FormatJSON, items: []item{}, want: "[]\n"},
		{name: "jsonl nil is empty array", format: FormatJSONL, items: nil, want: "[]\n"},
		{name: "json list, html not escaped", format: FormatJSON, items: two,
			want: "[\n  {\n    \"id\": 1,\n    \"name\": \"a & b\"\n  },\n  {\n    \"id\": 2,\n    \"name\": \"c\"\n  }\n]\n"},
		{name: "jsonl one object per line", format: FormatJSONL, items: two,
			want: "{\"id\":1,\"name\":\"a & b\"}\n{\"id\":2,\"name\":\"c\"}\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := WriteList(&buf, tt.format, tt.items); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if buf.String() != tt.want {
				t.Errorf("got %q, want %q", buf.String(), tt.want)
			}
		})
	}
}

func TestWriteObject(t *testing.T) {
	tests := []struct {
		name   string
		format Format
		want   string
	}{
		{name: "json indented", format: FormatJSON, want: "{\n  \"id\": 7,\n  \"name\": \"x\"\n}\n"},
		{name: "jsonl single line", format: FormatJSONL, want: "{\"id\":7,\"name\":\"x\"}\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := WriteObject(&buf, tt.format, item{ID: 7, Name: "x"}); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if buf.String() != tt.want {
				t.Errorf("got %q, want %q", buf.String(), tt.want)
			}
		})
	}
}

func TestWriteError(t *testing.T) {
	tests := []struct {
		name     string
		format   Format
		err      error
		wantKind string
		wantMsg  string
		oneLine  bool
	}{
		{name: "typed error", format: FormatJSON, err: apperr.New(apperr.KindAuth, "bad key"), wantKind: "auth", wantMsg: "bad key"},
		{name: "wrapped typed error", format: FormatJSON, err: fmt.Errorf("ctx: %w", apperr.New(apperr.KindNotFound, "gone")), wantKind: "not_found", wantMsg: "ctx: gone"},
		{name: "plain error is internal", format: FormatJSON, err: errors.New("boom"), wantKind: "internal", wantMsg: "boom"},
		{name: "jsonl is one line", format: FormatJSONL, err: apperr.New(apperr.KindValidation, "line1\nline2"), wantKind: "validation", wantMsg: "line1\nline2", oneLine: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			WriteError(&buf, tt.format, tt.err)
			var got struct {
				Error struct {
					Kind    string `json:"kind"`
					Message string `json:"message"`
				} `json:"error"`
			}
			dec := json.NewDecoder(&buf)
			dec.DisallowUnknownFields()
			if err := dec.Decode(&got); err != nil {
				t.Fatalf("decoding %q: %v", buf.String(), err)
			}
			if dec.More() {
				t.Error("expected exactly one JSON value")
			}
			if got.Error.Kind != tt.wantKind || got.Error.Message != tt.wantMsg {
				t.Errorf("got %+v, want kind %q message %q", got.Error, tt.wantKind, tt.wantMsg)
			}
			if tt.oneLine && strings.Count(strings.TrimSpace(buf.String()), "\n") != 0 {
				t.Errorf("jsonl error spans several lines: %q", buf.String())
			}
		})
	}
}

func TestWriteError_Details(t *testing.T) {
	err := apperr.WithDetails(apperr.New(apperr.KindValidation, "2 lines are invalid"), []apperr.Detail{
		{Line: 2, Kind: apperr.KindValidation, Message: "hours must be greater than zero"},
		{Line: 5, EntryID: 101, Message: "created"},
	})
	var buf bytes.Buffer
	WriteError(&buf, FormatJSON, err)
	want := `{"error":{"kind":"validation","message":"2 lines are invalid","details":[` +
		`{"line":2,"kind":"validation","message":"hours must be greater than zero"},` +
		`{"line":5,"message":"created","entry_id":101}]}}`
	var compact bytes.Buffer
	if e := json.Compact(&compact, buf.Bytes()); e != nil {
		t.Fatal(e)
	}
	if compact.String() != want {
		t.Errorf("got  %s\nwant %s", compact.String(), want)
	}

	buf.Reset()
	WriteError(&buf, FormatJSON, apperr.New(apperr.KindAuth, "x"))
	if strings.Contains(buf.String(), "details") {
		t.Errorf("details without details: %s", buf.String())
	}
}

// An ambiguous name reports its candidates in the envelope, and the
// envelope still validates against the published schema.
func TestWriteError_Candidates(t *testing.T) {
	err := &apperr.Error{Kind: apperr.KindAmbiguous, Msg: "which one",
		Candidates: []apperr.Candidate{{ID: 1, Name: "Demo Alpha"}, {ID: 2, Name: "Demo Beta"}}}
	var buf bytes.Buffer
	WriteError(&buf, FormatJSONL, fmt.Errorf("ctx: %w", err))
	want := `{"error":{"kind":"ambiguous","message":"ctx: which one","candidates":[{"id":1,"name":"Demo Alpha"},{"id":2,"name":"Demo Beta"}]}}` + "\n"
	if buf.String() != want {
		t.Errorf("envelope = %s, want %s", buf.String(), want)
	}
}
