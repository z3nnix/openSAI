package telegram

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"OpenSAI/internal/transport"
	"OpenSAI/pkg/formatting"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

const platformName = "telegram"

type Options struct {
	Token string
	Debug bool
}

type Adapter struct {
	api   *tgbotapi.BotAPI
	debug bool
}

func New(opts Options) (*Adapter, error) {
	api, err := tgbotapi.NewBotAPI(opts.Token)
	if err != nil {
		return nil, fmt.Errorf("telegram init: %w", err)
	}
	api.Debug = opts.Debug
	return &Adapter{
		api:   api,
		debug: opts.Debug,
	}, nil
}

func (a *Adapter) Name() string {
	return platformName
}

func (a *Adapter) BotUsername() string {
	return a.api.Self.UserName
}

func (a *Adapter) Start(ctx context.Context, _ []transport.CommandSpec, handlers transport.Handlers) error {
	log.Printf("[telegram] authorized as @%s", a.api.Self.UserName)

	go func() {
		<-ctx.Done()
		a.api.StopReceivingUpdates()
	}()

	for {
		if ctx.Err() != nil {
			return nil
		}

		func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("[telegram] recovered from panic in update loop: %v", r)
				}
			}()

			u := tgbotapi.NewUpdate(0)
			u.Timeout = 60
			updates := a.api.GetUpdatesChan(u)
			log.Println("[telegram] listening for updates...")

			for {
				select {
				case <-ctx.Done():
					return
				case update, ok := <-updates:
					if !ok {
						return
					}
					if update.Message == nil {
						continue
					}

					msg := a.toIncoming(update.Message)
					resp := &responder{
						adapter: a,
						chatID:  update.Message.Chat.ID,
					}
					go handlers.OnMessage(ctx, a, msg, resp)
				}
			}
		}()

		if ctx.Err() != nil {
			return nil
		}

		log.Println("[telegram] update channel closed, reconnecting in 5s...")
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(5 * time.Second):
		}
	}
}

func (a *Adapter) toIncoming(m *tgbotapi.Message) transport.IncomingMessage {
	chatID := strconv.FormatInt(m.Chat.ID, 10)
	senderID := ""
	senderName := ""
	if m.From != nil {
		senderID = strconv.FormatInt(m.From.ID, 10)
		senderName = m.From.UserName
		if senderName == "" {
			senderName = m.From.FirstName
		}
	}

	isReplyToBot := false
	replyToMessageID := ""
	replyToText := ""
	if m.ReplyToMessage != nil {
		replyToMessageID = strconv.Itoa(m.ReplyToMessage.MessageID)
		replyToText = m.ReplyToMessage.Text
		if m.ReplyToMessage.From != nil {
			if m.ReplyToMessage.From.ID == a.api.Self.ID || m.ReplyToMessage.From.UserName == a.api.Self.UserName {
				isReplyToBot = true
			}
		}
	}

	chat := m.Chat
	from := m.From
	isAdmin := func(ctx context.Context) (bool, error) {
		if chat.IsPrivate() {
			return true, nil
		}
		if from == nil {
			return false, nil
		}
		admins, err := a.api.GetChatAdministrators(tgbotapi.ChatAdministratorsConfig{
			ChatConfig: tgbotapi.ChatConfig{ChatID: chat.ID},
		})
		if err != nil {
			return false, err
		}
		for _, admin := range admins {
			if admin.User != nil && admin.User.ID == from.ID {
				return true, nil
			}
		}
		return false, nil
	}

	isDirectMention := false
	textWithoutMention := m.Text
	if a.api.Self.UserName != "" && !strings.HasPrefix(strings.TrimSpace(m.Text), "/") {
		mention := "@" + a.api.Self.UserName
		if cleaned, removed := removeMentionInsensitive(m.Text, mention); removed {
			isDirectMention = true
			textWithoutMention = cleaned
		}
	}

	return transport.IncomingMessage{
		Platform:           platformName,
		ChatID:             chatID,
		ChatKey:            platformName + ":" + chatID,
		MessageID:          strconv.Itoa(m.MessageID),
		ReplyToMessageID:   replyToMessageID,
		ReplyToText:        replyToText,
		SenderID:           senderID,
		SenderName:         senderName,
		Text:               m.Text,
		TextWithoutMention: textWithoutMention,
		Timestamp:          time.Unix(int64(m.Date), 0),
		IsReplyToBot:       isReplyToBot,
		IsDirectMention:    isDirectMention,
		IsAdmin:            isAdmin,
	}
}

func removeMentionInsensitive(text, mention string) (string, bool) {
	lowerText := strings.ToLower(text)
	lowerMention := strings.ToLower(mention)
	if !strings.Contains(lowerText, lowerMention) {
		return text, false
	}

	textRunes := []rune(text)
	lowerRunes := []rune(lowerText)
	mentionRunes := []rune(lowerMention)
	mLen := len(mentionRunes)

	var out []rune
	removed := false
	for i := 0; i < len(textRunes); {
		if i+mLen <= len(lowerRunes) && runesEqual(lowerRunes[i:i+mLen], mentionRunes) {
			out = append(out, ' ')
			i += mLen
			removed = true
			continue
		}
		out = append(out, textRunes[i])
		i++
	}
	return strings.TrimSpace(string(out)), removed
}

func runesEqual(a, b []rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (a *Adapter) sendWithRetry(ctx context.Context, msg tgbotapi.Chattable) error {
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		_, err = a.api.Send(msg)
		if err == nil {
			return nil
		}
		log.Printf("[telegram] send attempt %d failed: %v", attempt+1, err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * time.Second):
		}
	}
	return err
}

type responder struct {
	adapter *Adapter
	chatID  int64
}

func (r *responder) Reply(ctx context.Context, out transport.OutgoingMessage) error {
	msg := tgbotapi.NewMessage(r.chatID, out.Text)
	if out.ReplyToMessageID != "" {
		if id, err := strconv.Atoi(out.ReplyToMessageID); err == nil {
			msg.ReplyToMessageID = id
		}
	}
	return r.adapter.sendWithRetry(ctx, msg)
}

func (r *responder) ReplyFetch(ctx context.Context, stats transport.FetchStats) error {
	text := fmt.Sprintf(
		"%s\n————————————————————\n*Время жизни:* %s\n*Движок ответов:* %s\n*Словарный запас\\:* %d фраз\n\n_Powered by [OpenSAI](https://github.com/z3nnix/openSAI)_",
		formatting.EscapeMarkdownV2(stats.InfoText),
		formatting.EscapeMarkdownV2(formatting.Duration(stats.Uptime)),
		formatting.EscapeMarkdownV2(stats.EngineName),
		stats.PhraseCount,
	)
	msg := tgbotapi.NewMessage(r.chatID, text)
	msg.ParseMode = "MarkdownV2"
	return r.adapter.sendWithRetry(ctx, msg)
}

func (r *responder) SendTyping(_ context.Context) error {
	typing := tgbotapi.NewChatAction(r.chatID, tgbotapi.ChatTyping)
	_, err := r.adapter.api.Request(typing)
	return err
}
