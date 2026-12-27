package engines

import (
	"testing"
	"time"

	"OpenSAI/internal/transport"
)

type fakeStore struct {
	vocab   map[string][]string
	global  []string
	appends []string
}

func (f *fakeStore) Vocab(chatKey string) []string {
	if v, ok := f.vocab[chatKey]; ok {
		return v
	}
	return f.global
}
func (f *fakeStore) VocabCount() int { return len(f.global) }
func (f *fakeStore) AppendPhrase(_ string, phrase string) error {
	f.appends = append(f.appends, phrase)
	f.global = append(f.global, phrase)
	return nil
}
func (f *fakeStore) IsNeglected(string) bool               { return false }
func (f *fakeStore) ToggleNeglected(string) (bool, error)  { return false, nil }
func (f *fakeStore) Reload() error                         { return nil }

func TestRegistryRejectsRemovedSML(t *testing.T) {
	if _, err := New("smlV1", Deps{}); err == nil {
		t.Fatal("expected smlV1 to be removed from registry")
	}
	for _, name := range []string{"stupidV1", "embeddingsV1"} {
		if _, err := New(name, Deps{}); err != nil {
			t.Fatalf("expected %s to be registered: %v", name, err)
		}
	}
}

func TestPickUniqueNoInfiniteLoop(t *testing.T) {
	state := NewSharedState(15)
	pool := []string{"one", "two", "three"}
	for i := 0; i < 30; i++ {
		if _, ok := state.PickUnique(pool); !ok {
			t.Fatal("expected a phrase to be picked")
		}
	}
}

func TestLevenshteinRunesCyrillic(t *testing.T) {
	dist := LevenshteinRunes([]rune("привет"), []rune("превет"))
	if dist != 1 {
		t.Fatalf("expected rune distance 1 for Cyrillic typo, got %d", dist)
	}
}

func TestEmbeddingsV1Behavior(t *testing.T) {
	st := &fakeStore{
		global: []string{"бургер", "пицца"},
		vocab: map[string][]string{
			"discord:1": {"локальный"},
		},
	}

	eng := NewEmbeddingsV1(Deps{
		Names:           map[string]bool{"бот": true},
		Responses:       []string{"да?", "ага"},
		Store:           st,
		CommandPrefix:   "/",
		TypingDelay:     time.Millisecond,
		RandomEvery:     2,
		HistorySize:     15,
		CaseInsensitive: true,
	})

	// Exact name uses chat-specific vocabulary (respects amnesia).
	reply, ok := eng.Process(transport.IncomingMessage{ChatKey: "discord:1", Text: "БОТ"})
	if !ok || reply.Text != "локальный" {
		t.Fatalf("expected local vocab reply 'локальный', got %q (ok=%v)", reply.Text, ok)
	}

	// Substring mention uses configured responses.
	reply, ok = eng.Process(transport.IncomingMessage{ChatKey: "telegram:1", Text: "привет бот как дела"})
	if !ok || (reply.Text != "да?" && reply.Text != "ага") {
		t.Fatalf("expected configured response, got %q (ok=%v)", reply.Text, ok)
	}

	// Non-matching phrases learn and trigger random reply on RandomEvery=2.
	if _, ok := eng.Process(transport.IncomingMessage{ChatKey: "telegram:1", Text: "первое"}); ok {
		t.Fatal("did not expect reply on message 1")
	}
	if _, ok := eng.Process(transport.IncomingMessage{ChatKey: "telegram:1", Text: "второе"}); !ok {
		t.Fatal("expected random reply on message 2")
	}
}

func TestStupidV1ReplyToBot(t *testing.T) {
	st := &fakeStore{global: []string{"ответ"}}
	eng := NewStupidV1(Deps{
		Names:           map[string]bool{"бот": true},
		Responses:       []string{"что?"},
		Store:           st,
		CommandPrefix:   "/",
		RandomEvery:     0,
		HistorySize:     15,
		CaseInsensitive: true,
	})

	reply, ok := eng.Process(transport.IncomingMessage{
		ChatKey:      "telegram:1",
		Text:         "ну че",
		IsReplyToBot: true,
	})
	if !ok || reply.Text != "ответ" {
		t.Fatalf("expected reply 'ответ', got %q (ok=%v)", reply.Text, ok)
	}
}
