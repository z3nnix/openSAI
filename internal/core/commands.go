package core

import (
	"context"
	"log"
	"strings"
	"time"

	"OpenSAI/internal/store"
	"OpenSAI/internal/transport"
)

// Command handles an explicit bot command on any platform.
type Command interface {
	Spec() transport.CommandSpec
	Execute(ctx context.Context, adapter transport.Adapter, event transport.CommandEvent, resp transport.Responder) error
}

// Registry stores commands by lowercase name.
type Registry struct {
	order    []string
	commands map[string]Command
}

func NewRegistry() *Registry {
	return &Registry{
		commands: make(map[string]Command),
	}
}

func (r *Registry) Register(cmd Command) {
	name := strings.ToLower(strings.TrimSpace(cmd.Spec().Name))
	if _, exists := r.commands[name]; !exists {
		r.order = append(r.order, name)
	}
	r.commands[name] = cmd
}

func (r *Registry) Lookup(name string) (Command, bool) {
	cmd, ok := r.commands[strings.ToLower(strings.TrimSpace(name))]
	return cmd, ok
}

func (r *Registry) Specs() []transport.CommandSpec {
	specs := make([]transport.CommandSpec, 0, len(r.order))
	for _, name := range r.order {
		specs = append(specs, r.commands[name].Spec())
	}
	return specs
}

// FetchCommand prints bot status, uptime, engine name, and vocabulary size.
type FetchCommand struct {
	startTime  time.Time
	infoText   string
	engineName string
	store      store.Store
}

func NewFetchCommand(startTime time.Time, infoText, engineName string, st store.Store) *FetchCommand {
	return &FetchCommand{
		startTime:  startTime,
		infoText:   infoText,
		engineName: engineName,
		store:      st,
	}
}

func (c *FetchCommand) Spec() transport.CommandSpec {
	return transport.CommandSpec{
		Name:        "fetch",
		Description: "Show OpenSAI status, uptime, engine, and vocabulary size",
	}
}

func (c *FetchCommand) Execute(ctx context.Context, _ transport.Adapter, _ transport.CommandEvent, resp transport.Responder) error {
	stats := transport.FetchStats{
		InfoText:    c.infoText,
		Uptime:      time.Since(c.startTime),
		EngineName:  c.engineName,
		PhraseCount: c.store.VocabCount(),
	}
	return resp.ReplyFetch(ctx, stats)
}

// AmnesiaCommand toggles local-only vocabulary isolation for the current chat.
type AmnesiaCommand struct {
	store store.Store
}

func NewAmnesiaCommand(st store.Store) *AmnesiaCommand {
	return &AmnesiaCommand{store: st}
}

func (c *AmnesiaCommand) Spec() transport.CommandSpec {
	return transport.CommandSpec{
		Name:        "amnesia",
		Description: "Toggle local-only vocabulary mode for this chat (admins only)",
	}
}

func (c *AmnesiaCommand) Execute(ctx context.Context, _ transport.Adapter, event transport.CommandEvent, resp transport.Responder) error {
	if event.Message.IsAdmin == nil {
		return resp.Reply(ctx, transport.OutgoingMessage{Text: "❌"})
	}

	isAdmin, err := event.Message.IsAdmin(ctx)
	if err != nil {
		log.Printf("[%s] admin check failed for %s: %v", event.Message.Platform, event.Message.ChatKey, err)
		return nil
	}
	if !isAdmin {
		return resp.Reply(ctx, transport.OutgoingMessage{Text: "❌"})
	}

	added, err := c.store.ToggleNeglected(event.Message.ChatKey)
	if err != nil {
		log.Printf("[%s] toggle neglected failed for %s: %v", event.Message.Platform, event.Message.ChatKey, err)
		return resp.Reply(ctx, transport.OutgoingMessage{Text: "❌"})
	}

	if added {
		log.Printf("[%s] chat %s added to neglected list", event.Message.Platform, event.Message.ChatKey)
	} else {
		log.Printf("[%s] chat %s removed from neglected list", event.Message.Platform, event.Message.ChatKey)
	}

	return resp.Reply(ctx, transport.OutgoingMessage{Text: "✅"})
}
