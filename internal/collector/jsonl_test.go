package collector

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestJSONLAppendAndFilter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "dataset.jsonl")
	col, err := NewJSONL(path, []string{"http://", "https://"})
	if err != nil {
		t.Fatalf("NewJSONL failed: %v", err)
	}
	defer col.Close()

	if err := col.Append(Record{TS: 1, Platform: "discord", ChatKey: "discord:1", MsgID: "10", SenderID: "u1", Text: "  привет  "}); err != nil {
		t.Fatal(err)
	}
	if err := col.Append(Record{TS: 2, Platform: "discord", ChatKey: "discord:1", MsgID: "11", SenderID: "u1", Text: "https://spam.example"}); err != nil {
		t.Fatal(err)
	}
	if err := col.Append(Record{TS: 3, Platform: "discord", ChatKey: "discord:1", MsgID: "12", SenderID: "u1", Text: "   "}); err != nil {
		t.Fatal(err)
	}
	if err := col.Append(Record{TS: 4, Platform: "discord", ChatKey: "discord:1", ReplyToID: "10", SenderID: "lenka", IsBot: true, Text: "здарова", Engine: "LenkaV1"}); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d: %q", len(lines), string(raw))
	}

	var r1, r2 Record
	if err := json.Unmarshal([]byte(lines[0]), &r1); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(lines[1]), &r2); err != nil {
		t.Fatal(err)
	}
	if r1.Text != "привет" || r1.MsgID != "10" || r1.IsBot {
		t.Fatalf("unexpected first record: %+v", r1)
	}
	if r2.Text != "здарова" || r2.ReplyToID != "10" || !r2.IsBot || r2.Engine != "LenkaV1" {
		t.Fatalf("unexpected second record: %+v", r2)
	}
}
