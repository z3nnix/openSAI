package engines

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"OpenSAI/internal/transport"
)

func TestLenkaV1HistoryAndSampling(t *testing.T) {
	var seen []lenkaRequest
	replies := []string{"ем воздух", "сам такой"}
	idx := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/generate" || r.Method != http.MethodPost {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		var req lenkaRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode failed: %v", err)
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		seen = append(seen, req)
		resp := lenkaResponse{Reply: replies[idx]}
		idx++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	st := &fakeStore{global: []string{"запасной"}}
	eng := NewLenkaV1(Deps{
		Names:           map[string]bool{"леночка": true},
		Responses:       []string{"а?"},
		Store:           st,
		CommandPrefix:   "/",
		TypingDelay:     time.Millisecond,
		RandomEvery:     0,
		HistorySize:     10,
		CaseInsensitive: true,
		Lenka: LenkaOptions{
			Endpoint:          srv.URL,
			Timeout:           time.Second,
			HistoryTurns:      3,
			MaxNewTokens:      32,
			Temperature:       1.2,
			TopP:              0.9,
			TopK:              30,
			RepetitionPenalty: 1.15,
			NoRepeatNgramSize: 2,
			SchizoProb:        0.2,
			SchizoTemp:        1.4,
			FallbackToVocab:   true,
		},
	})

	if _, ok := eng.Process(transport.IncomingMessage{ChatKey: "tg:1", Text: "всем привет"}); ok {
		t.Fatal("did not expect reply without trigger")
	}

	reply, ok := eng.Process(transport.IncomingMessage{ChatKey: "tg:1", Text: "Леночка, что делаешь?"})
	if !ok || reply.Text != "ем воздух" {
		t.Fatalf("got (%q, %v), want (ем воздух, true)", reply.Text, ok)
	}

	reply, ok = eng.Process(transport.IncomingMessage{ChatKey: "tg:1", Text: "понятно", IsReplyToBot: true})
	if !ok || reply.Text != "сам такой" {
		t.Fatalf("got (%q, %v), want (сам такой, true)", reply.Text, ok)
	}

	if len(seen) != 2 {
		t.Fatalf("expected 2 requests, got %d", len(seen))
	}
	wantFirst := []string{"всем привет", "что делаешь"}
	if !reflect.DeepEqual(seen[0].History, wantFirst) {
		t.Fatalf("first history=%v, want %v", seen[0].History, wantFirst)
	}
	wantSecond := []string{"что делаешь", "ем воздух", "понятно"}
	if !reflect.DeepEqual(seen[1].History, wantSecond) {
		t.Fatalf("second history=%v, want %v", seen[1].History, wantSecond)
	}
	if seen[0].Temperature != 1.2 || seen[0].MaxNewTokens != 32 || seen[0].SchizoProb != 0.2 {
		t.Fatalf("unexpected sampling params: %+v", seen[0])
	}
}

func TestLenkaV1Fallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	st := &fakeStore{global: []string{"картошка", "привет мир"}}
	eng := NewLenkaV1(Deps{
		Names:           map[string]bool{"лена": true},
		Responses:       []string{"не понял"},
		Store:           st,
		CommandPrefix:   "/",
		CaseInsensitive: true,
		Lenka: LenkaOptions{
			Endpoint:        srv.URL + "/generate",
			Timeout:         time.Second,
			FallbackToVocab: true,
		},
	})

	reply, ok := eng.Process(transport.IncomingMessage{ChatKey: "tg:1", Text: "лена привет мир"})
	if !ok || reply.Text != "привет мир" {
		t.Fatalf("expected vocab fallback 'привет мир', got (%q, %v)", reply.Text, ok)
	}

	engNoFallback := NewLenkaV1(Deps{
		Names:           map[string]bool{"лена": true},
		Responses:       []string{"не понял"},
		Store:           st,
		CommandPrefix:   "/",
		CaseInsensitive: true,
		Lenka: LenkaOptions{
			Endpoint:        srv.URL + "/generate",
			Timeout:         time.Second,
			FallbackToVocab: false,
		},
	})

	reply, ok = engNoFallback.Process(transport.IncomingMessage{ChatKey: "tg:1", Text: "лена картошка"})
	if !ok || reply.Text != "не понял" {
		t.Fatalf("expected response fallback 'не понял', got (%q, %v)", reply.Text, ok)
	}
}

func TestLenkaV1BarePingUsesResponses(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		http.Error(w, "should not be called", http.StatusInternalServerError)
	}))
	defer srv.Close()

	eng := NewLenkaV1(Deps{
		Names:           map[string]bool{"лена": true},
		Responses:       []string{"чё"},
		CommandPrefix:   "/",
		CaseInsensitive: true,
		Lenka: LenkaOptions{
			Endpoint: srv.URL,
			Timeout:  time.Second,
		},
	})

	reply, ok := eng.Process(transport.IncomingMessage{
		ChatKey:            "dc:1",
		Text:               "<@123>",
		TextWithoutMention: "",
		IsDirectMention:    true,
	})
	if !ok || reply.Text != "чё" {
		t.Fatalf("expected bare ping response 'чё', got (%q, %v)", reply.Text, ok)
	}
	if called {
		t.Fatal("did not expect HTTP call on bare ping")
	}
}

func TestLenkaV1LlamaCompletion(t *testing.T) {
	var seen llamaCompletionRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/completion" || r.Method != http.MethodPost {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&seen); err != nil {
			t.Errorf("decode failed: %v", err)
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(llamaCompletionResponse{
			Content: " я тут https://spam.test <|endoftext|> лишнее",
		})
	}))
	defer srv.Close()

	eng := NewLenkaV1(Deps{
		Names:           map[string]bool{"лена": true},
		Responses:       []string{"а?"},
		CommandPrefix:   "/",
		CaseInsensitive: true,
		Lenka: LenkaOptions{
			Endpoint:          srv.URL + "/completion",
			Timeout:           time.Second,
			HistoryTurns:      3,
			MaxNewTokens:      40,
			Temperature:       0.85,
			TopP:              0.88,
			TopK:              40,
			RepetitionPenalty: 1.18,
			SchizoProb:        0,
		},
	})

	eng.Process(transport.IncomingMessage{ChatKey: "dc:1", Text: "привет"})
	eng.Process(transport.IncomingMessage{ChatKey: "dc:1", Text: "здарова"})
	reply, ok := eng.Process(transport.IncomingMessage{ChatKey: "dc:1", Text: "лена ты где"})
	if !ok || reply.Text != "я тут" {
		t.Fatalf("got (%q, %v), want (я тут, true)", reply.Text, ok)
	}
	wantPrompt := "@@ПЕРВЫЙ@@ привет @@ВТОРОЙ@@ здарова @@ПЕРВЫЙ@@ ты где @@ВТОРОЙ@@"
	if seen.Prompt != wantPrompt {
		t.Fatalf("prompt=%q, want %q", seen.Prompt, wantPrompt)
	}
	if seen.NPredict != 40 || seen.Temperature != 0.85 || seen.TopP != 0.88 || seen.RepeatPenalty != 1.18 {
		t.Fatalf("unexpected llama params: %+v", seen)
	}
}
