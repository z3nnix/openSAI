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
	for _, name := range []string{"stupidV1", "embeddingsV1", "lenkaV1"} {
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

func TestStripMentionsAndNames(t *testing.T) {
	names := map[string]bool{"леночка": true, "бот": true}

	cases := []struct {
		name      string
		msg       transport.IncomingMessage
		wantText  string
		wantTrig  bool
	}{
		{
			name: "discord bare ping",
			msg: transport.IncomingMessage{
				Text:               "<@12345>",
				TextWithoutMention: "",
				IsDirectMention:    true,
			},
			wantText: "",
			wantTrig: true,
		},
		{
			name: "discord ping with text",
			msg: transport.IncomingMessage{
				Text:               "<@12345> соси",
				TextWithoutMention: "соси",
				IsDirectMention:    true,
			},
			wantText: "соси",
			wantTrig: true,
		},
		{
			name: "discord ping plus name and punctuation only",
			msg: transport.IncomingMessage{
				Text:               "<@12345> Леночка, 🌷!",
				TextWithoutMention: "Леночка, 🌷!",
				IsDirectMention:    true,
			},
			wantText: "",
			wantTrig: true,
		},
		{
			name: "name with question",
			msg: transport.IncomingMessage{
				Text: "Леночка, как дела?",
			},
			wantText: "как дела",
			wantTrig: true,
		},
		{
			name: "plain message",
			msg: transport.IncomingMessage{
				Text: "обычное сообщение",
			},
			wantText: "обычное сообщение",
			wantTrig: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotText, gotTrig := StripMentionsAndNames(tc.msg, names, true)
			if gotText != tc.wantText || gotTrig != tc.wantTrig {
				t.Fatalf("got (%q, %v), want (%q, %v)", gotText, gotTrig, tc.wantText, tc.wantTrig)
			}
		})
	}
}

func TestEmbeddingsV1Behavior(t *testing.T) {
	st := &fakeStore{
		global: []string{"бургер", "пицца", "привет как дела", "сам соси"},
		vocab: map[string][]string{
			"discord:1": {"локальный"},
		},
	}

	eng := NewEmbeddingsV1(Deps{
		Names:           map[string]bool{"бот": true},
		Responses:       []string{"ч", "ага"},
		Store:           st,
		CommandPrefix:   "/",
		TypingDelay:     time.Millisecond,
		RandomEvery:     2,
		HistorySize:     15,
		CaseInsensitive: true,
	})

	reply, ok := eng.Process(transport.IncomingMessage{ChatKey: "discord:1", Text: "БОТ"})
	if !ok || (reply.Text != "ч" && reply.Text != "ага") {
		t.Fatalf("expected configured response for bare name, got %q (ok=%v)", reply.Text, ok)
	}

	reply, ok = eng.Process(transport.IncomingMessage{
		ChatKey:            "discord:1",
		Text:               "<@12345>",
		TextWithoutMention: "",
		IsDirectMention:    true,
	})
	if !ok || (reply.Text != "ч" && reply.Text != "ага") {
		t.Fatalf("expected configured response for bare ping, got %q (ok=%v)", reply.Text, ok)
	}

	reply, ok = eng.Process(transport.IncomingMessage{
		ChatKey:            "discord:1",
		Text:               "<@12345> привет",
		TextWithoutMention: "привет",
		IsDirectMention:    true,
	})
	if !ok || reply.Text != "локальный" {
		t.Fatalf("expected local vocab reply 'локальный', got %q (ok=%v)", reply.Text, ok)
	}

	reply, ok = eng.Process(transport.IncomingMessage{ChatKey: "telegram:1", Text: "привет бот как дела"})
	if !ok || reply.Text != "привет как дела" {
		t.Fatalf("expected closest phrase 'привет как дела', got %q (ok=%v)", reply.Text, ok)
	}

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

	reply, ok = eng.Process(transport.IncomingMessage{
		ChatKey:            "discord:1",
		Text:               "<@123>",
		TextWithoutMention: "",
		IsDirectMention:    true,
	})
	if !ok || reply.Text != "что?" {
		t.Fatalf("expected response 'что?' for bare ping, got %q (ok=%v)", reply.Text, ok)
	}

	reply, ok = eng.Process(transport.IncomingMessage{
		ChatKey:            "discord:1",
		Text:               "<@123> соси",
		TextWithoutMention: "соси",
		IsDirectMention:    true,
	})
	if !ok || reply.Text == "что?" {
		t.Fatalf("expected vocab reply (not configured response 'что?') for ping with text, got %q (ok=%v)", reply.Text, ok)
	}
}
