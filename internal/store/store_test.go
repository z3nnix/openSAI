package store

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestFileStoreNeglectedAndIsolation(t *testing.T) {
	dir := t.TempDir()
	vocabPath := filepath.Join(dir, "vocabulary.bot")
	neglectedPath := filepath.Join(dir, "neglected.bot")
	localDir := filepath.Join(dir, "local_dicts")

	// Seed a legacy bare Telegram ID (no platform prefix).
	if err := os.WriteFile(neglectedPath, []byte("12345\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := NewFileStore(vocabPath, neglectedPath, localDir, []string{"http://", "https://", "@"})
	if err != nil {
		t.Fatalf("NewFileStore failed: %v", err)
	}

	if !st.IsNeglected("telegram:12345") {
		t.Fatal("expected legacy bare ID to map to telegram:12345")
	}
	if st.IsNeglected("discord:12345") {
		t.Fatal("expected discord:12345 not to collide with telegram:12345")
	}

	// Global chat writes to global vocabulary; blocked phrases are skipped.
	if err := st.AppendPhrase("discord:999", "hello world"); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendPhrase("discord:999", "https://example.com"); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendPhrase("discord:999", "ping @someone"); err != nil {
		t.Fatal(err)
	}
	if st.VocabCount() != 1 {
		t.Fatalf("expected 1 global phrase, got %d", st.VocabCount())
	}

	// Neglected chat writes only to its local dictionary.
	if err := st.AppendPhrase("telegram:12345", "local only"); err != nil {
		t.Fatal(err)
	}
	if st.VocabCount() != 1 {
		t.Fatalf("expected global count to stay 1, got %d", st.VocabCount())
	}
	local := st.Vocab("telegram:12345")
	if len(local) != 1 || local[0] != "local only" {
		t.Fatalf("unexpected local vocab: %v", local)
	}

	// Toggle off persists to disk.
	added, err := st.ToggleNeglected("telegram:12345")
	if err != nil {
		t.Fatal(err)
	}
	if added {
		t.Fatal("expected added=false when removing existing chat")
	}
	if st.IsNeglected("telegram:12345") {
		t.Fatal("expected telegram:12345 to be removed")
	}
}

func TestFileStoreToggleCreatesMissingFile(t *testing.T) {
	dir := t.TempDir()
	st, err := NewFileStore(
		filepath.Join(dir, "vocab.bot"),
		filepath.Join(dir, "neglected.bot"),
		filepath.Join(dir, "local"),
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	added, err := st.ToggleNeglected("discord:42")
	if err != nil {
		t.Fatal(err)
	}
	if !added || !st.IsNeglected("discord:42") {
		t.Fatal("expected discord:42 to be added to newly created neglected.bot")
	}
}

func TestFileStoreConcurrentAppend(t *testing.T) {
	dir := t.TempDir()
	st, err := NewFileStore(
		filepath.Join(dir, "vocab.bot"),
		filepath.Join(dir, "neglected.bot"),
		filepath.Join(dir, "local"),
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 25; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_ = st.AppendPhrase("telegram:1", fmt.Sprintf("phrase-%d", i))
		}(i)
	}
	wg.Wait()

	if st.VocabCount() != 25 {
		t.Fatalf("expected 25 phrases, got %d", st.VocabCount())
	}
}
