package transport

import (
	"context"
	"time"
)

// CommandSpec describes a platform-agnostic bot command so adapters like
// Discord can register native slash commands.
type CommandSpec struct {
	Name        string
	Description string
}

// FetchStats holds platform-independent data rendered by the /fetch command.
type FetchStats struct {
	InfoText    string
	Uptime      time.Duration
	EngineName  string
	PhraseCount int
}

// IncomingMessage normalizes a message received from any chat platform.
type IncomingMessage struct {
	Platform        string
	ChatID          string
	ChatKey         string
	MessageID       string
	SenderID        string
	SenderName      string
	Text            string
	Timestamp       time.Time
	IsReplyToBot    bool
	IsDirectMention bool
	IsAdmin         func(ctx context.Context) (bool, error)
}

// OutgoingMessage represents a reply to send back to a chat.
type OutgoingMessage struct {
	Text             string
	ReplyToMessageID string
}

// Responder encapsulates how an adapter sends replies for a specific event
// (regular message, Telegram command, Discord slash interaction, etc.).
type Responder interface {
	Reply(ctx context.Context, msg OutgoingMessage) error
	ReplyFetch(ctx context.Context, stats FetchStats) error
	SendTyping(ctx context.Context) error
}

// CommandEvent represents an explicitly invoked command (for example a native
// Discord slash command or a parsed prefix command).
type CommandEvent struct {
	Message IncomingMessage
	Name    string
	Args    string
	Target  string // optional @botUsername suffix (Telegram)
}

// Handlers are registered by the core router with each adapter.
type Handlers struct {
	OnMessage func(ctx context.Context, adapter Adapter, msg IncomingMessage, resp Responder)
	OnCommand func(ctx context.Context, adapter Adapter, cmd CommandEvent, resp Responder)
}

// Adapter connects the bot core to a specific input/output platform.
type Adapter interface {
	Name() string
	BotUsername() string
	Start(ctx context.Context, commands []CommandSpec, handlers Handlers) error
}
