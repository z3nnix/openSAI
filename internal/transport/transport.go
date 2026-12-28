package transport

import (
	"context"
	"time"
)

type CommandSpec struct {
	Name        string
	Description string
}

type FetchStats struct {
	InfoText    string
	Uptime      time.Duration
	EngineName  string
	PhraseCount int
}

type IncomingMessage struct {
	Platform           string
	ChatID             string
	ChatKey            string
	MessageID          string
	ReplyToMessageID   string
	ReplyToText        string
	SenderID           string
	SenderName         string
	Text               string
	TextWithoutMention string
	Timestamp          time.Time
	IsReplyToBot       bool
	IsDirectMention    bool
	IsAdmin            func(ctx context.Context) (bool, error)
}

type OutgoingMessage struct {
	Text             string
	ReplyToMessageID string
}

type Responder interface {
	Reply(ctx context.Context, msg OutgoingMessage) error
	ReplyFetch(ctx context.Context, stats FetchStats) error
	SendTyping(ctx context.Context) error
}

type CommandEvent struct {
	Message IncomingMessage
	Name    string
	Args    string
	Target  string
}

type Handlers struct {
	OnMessage func(ctx context.Context, adapter Adapter, msg IncomingMessage, resp Responder)
	OnCommand func(ctx context.Context, adapter Adapter, cmd CommandEvent, resp Responder)
}

type Adapter interface {
	Name() string
	BotUsername() string
	Start(ctx context.Context, commands []CommandSpec, handlers Handlers) error
}
