package core

import (
	"context"
	"testing"
	"time"

	"OpenSAI/internal/collector"
	"OpenSAI/internal/engines"
	"OpenSAI/internal/transport"
)

type mockCollector struct {
	records []collector.Record
}

func (c *mockCollector) Append(rec collector.Record) error {
	c.records = append(c.records, rec)
	return nil
}
func (c *mockCollector) Close() error { return nil }

type mockStore struct {
	neglected map[string]bool
	count     int
}

func (m *mockStore) Vocab(string) []string                { return nil }
func (m *mockStore) VocabCount() int                      { return m.count }
func (m *mockStore) AppendPhrase(string, string) error    { return nil }
func (m *mockStore) IsNeglected(key string) bool          { return m.neglected[key] }
func (m *mockStore) Reload() error                        { return nil }
func (m *mockStore) ToggleNeglected(key string) (bool, error) {
	if m.neglected[key] {
		delete(m.neglected, key)
		return false, nil
	}
	m.neglected[key] = true
	return true, nil
}

type mockAdapter struct {
	name     string
	username string
}

func (a *mockAdapter) Name() string        { return a.name }
func (a *mockAdapter) BotUsername() string { return a.username }
func (a *mockAdapter) Start(context.Context, []transport.CommandSpec, transport.Handlers) error {
	return nil
}

type mockResponder struct {
	replies    []string
	fetchStats *transport.FetchStats
}

func (r *mockResponder) Reply(_ context.Context, out transport.OutgoingMessage) error {
	r.replies = append(r.replies, out.Text)
	return nil
}
func (r *mockResponder) ReplyFetch(_ context.Context, stats transport.FetchStats) error {
	cp := stats
	r.fetchStats = &cp
	return nil
}
func (r *mockResponder) SendTyping(context.Context) error { return nil }

func TestRouterCommandsAndTargets(t *testing.T) {
	st := &mockStore{neglected: make(map[string]bool), count: 42}
	start := time.Now().Add(-10 * time.Second)
	reg := NewRegistry()
	reg.Register(NewFetchCommand(start, "info", "EmbeddingsV1", st))
	reg.Register(NewAmnesiaCommand(st))

	eng := engines.NewStupidV1(engines.Deps{Store: st, CommandPrefix: "/"})
	router := NewRouter(start, "/", reg, eng, NewRateLimiter(50, 80, time.Minute))

	adapter := &mockAdapter{name: "telegram", username: "mybot"}

	resp := &mockResponder{}
	router.HandleMessage(context.Background(), adapter, transport.IncomingMessage{
		Platform:  "telegram",
		ChatKey:   "telegram:1",
		Text:      "/fetch@otherbot",
		Timestamp: time.Now(),
	}, resp)
	if resp.fetchStats != nil {
		t.Fatal("expected /fetch@otherbot to be ignored")
	}

	resp = &mockResponder{}
	router.HandleMessage(context.Background(), adapter, transport.IncomingMessage{
		Platform:  "telegram",
		ChatKey:   "telegram:1",
		Text:      "/fetch@mybot",
		Timestamp: time.Now(),
	}, resp)
	if resp.fetchStats == nil || resp.fetchStats.PhraseCount != 42 {
		t.Fatalf("expected fetch stats with 42 phrases, got %+v", resp.fetchStats)
	}

	resp = &mockResponder{}
	router.HandleCommand(context.Background(), adapter, transport.CommandEvent{
		Name: "amnesia",
		Message: transport.IncomingMessage{
			Platform: "discord",
			ChatKey:  "discord:1",
			IsAdmin:  func(context.Context) (bool, error) { return false, nil },
		},
	}, resp)
	if len(resp.replies) != 1 || resp.replies[0] != "❌" {
		t.Fatalf("expected ❌ for non-admin, got %v", resp.replies)
	}

	resp = &mockResponder{}
	router.HandleCommand(context.Background(), adapter, transport.CommandEvent{
		Name: "amnesia",
		Message: transport.IncomingMessage{
			Platform: "discord",
			ChatKey:  "discord:1",
			IsAdmin:  func(context.Context) (bool, error) { return true, nil },
		},
	}, resp)
	if len(resp.replies) != 1 || resp.replies[0] != "✅" || !st.IsNeglected("discord:1") {
		t.Fatalf("expected ✅ and neglected state, got replies=%v", resp.replies)
	}
}

func TestRateLimiter(t *testing.T) {
	rl := NewRateLimiter(1, 2, time.Second)
	now := time.Now()

	if delay, ok := rl.Allow(now); !ok || delay != 0 {
		t.Fatalf("call 1: expected allow with 0 delay, got ok=%v delay=%v", ok, delay)
	}
	if delay, ok := rl.Allow(now); !ok || delay != time.Second {
		t.Fatalf("call 2: expected allow with 1s delay, got ok=%v delay=%v", ok, delay)
	}
	if _, ok := rl.Allow(now); ok {
		t.Fatal("call 3: expected hard limit rejection")
	}
	if delay, ok := rl.Allow(now.Add(2 * time.Second)); !ok || delay != 0 {
		t.Fatalf("after window: expected reset, got ok=%v delay=%v", ok, delay)
	}
}

func TestRouterDatasetCollector(t *testing.T) {
	st := &mockStore{neglected: map[string]bool{"discord:ignored": true}, count: 1}
	start := time.Now().Add(-10 * time.Second)
	eng := engines.NewStupidV1(engines.Deps{
		Names:           map[string]bool{"лена": true},
		Responses:       []string{"чо"},
		Store:           st,
		CommandPrefix:   "/",
		CaseInsensitive: true,
	})
	col := &mockCollector{}
	router := NewRouter(start, "/", NewRegistry(), eng, NewRateLimiter(50, 80, time.Minute))
	router.SetCollector(col, st.IsNeglected)
	adapter := &mockAdapter{name: "discord", username: "lenka"}

	resp := &mockResponder{}
	router.HandleMessage(context.Background(), adapter, transport.IncomingMessage{
		Platform:         "discord",
		ChatKey:          "discord:1",
		MessageID:        "m1",
		ReplyToMessageID: "m0",
		SenderID:         "u1",
		Text:             "привет всем",
		Timestamp:        time.Now(),
	}, resp)

	router.HandleMessage(context.Background(), adapter, transport.IncomingMessage{
		Platform:  "discord",
		ChatKey:   "discord:ignored",
		MessageID: "m2",
		SenderID:  "u2",
		Text:      "секрет",
		Timestamp: time.Now(),
	}, resp)

	router.HandleMessage(context.Background(), adapter, transport.IncomingMessage{
		Platform:  "discord",
		ChatKey:   "discord:1",
		MessageID: "m3",
		SenderID:  "u1",
		Text:      "/fetch",
		Timestamp: time.Now(),
	}, resp)

	router.HandleMessage(context.Background(), adapter, transport.IncomingMessage{
		Platform:           "discord",
		ChatKey:            "discord:1",
		MessageID:          "m4",
		SenderID:           "u1",
		Text:               "<@123> эй",
		TextWithoutMention: "эй",
		IsDirectMention:    true,
		Timestamp:          time.Now(),
	}, resp)

	if len(col.records) != 3 {
		t.Fatalf("expected 3 collected records, got %d: %+v", len(col.records), col.records)
	}
	if col.records[0].Text != "привет всем" || col.records[0].ReplyToID != "m0" || col.records[0].IsBot {
		t.Fatalf("unexpected record 0: %+v", col.records[0])
	}
	if col.records[1].Text != "эй" || col.records[1].MsgID != "m4" {
		t.Fatalf("unexpected record 1: %+v", col.records[1])
	}
	if col.records[2].Text != "чо" || !col.records[2].IsBot || col.records[2].ReplyToID != "m4" || col.records[2].Engine != "StupidV1" {
		t.Fatalf("unexpected record 2: %+v", col.records[2])
	}
}
