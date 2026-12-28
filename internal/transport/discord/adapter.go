package discord

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"OpenSAI/internal/transport"
	"OpenSAI/pkg/formatting"

	"github.com/bwmarrin/discordgo"
)

const (
	platformName   = "discord"
	maxMessageSize = 2000
	adminPermMask  = discordgo.PermissionAdministrator | discordgo.PermissionManageGuild | discordgo.PermissionManageMessages
)

type Options struct {
	Token            string
	GuildID          string
	RegisterCommands bool
}

type Adapter struct {
	session          *discordgo.Session
	guildID          string
	registerCommands bool

	mu       sync.RWMutex
	botID    string
	username string
}

func New(opts Options) (*Adapter, error) {
	session, err := discordgo.New("Bot " + opts.Token)
	if err != nil {
		return nil, fmt.Errorf("discord init: %w", err)
	}
	session.Identify.Intents = discordgo.IntentsGuildMessages | discordgo.IntentsDirectMessages | discordgo.IntentsMessageContent

	return &Adapter{
		session:          session,
		guildID:          strings.TrimSpace(opts.GuildID),
		registerCommands: opts.RegisterCommands,
	}, nil
}

func (a *Adapter) Name() string {
	return platformName
}

func (a *Adapter) BotUsername() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.username
}

func (a *Adapter) botUserID() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.botID
}

func (a *Adapter) Start(ctx context.Context, commands []transport.CommandSpec, handlers transport.Handlers) error {
	a.session.AddHandler(func(s *discordgo.Session, r *discordgo.Ready) {
		if r.User != nil {
			a.mu.Lock()
			a.botID = r.User.ID
			a.username = r.User.Username
			a.mu.Unlock()
			log.Printf("[discord] authorized as %s (%s)", r.User.Username, r.User.ID)
		}

		if a.registerCommands && len(commands) > 0 {
			a.syncSlashCommands(s, commands)
		}
	})

	a.session.AddHandler(func(s *discordgo.Session, m *discordgo.MessageCreate) {
		if m == nil || m.Author == nil || m.Author.Bot {
			return
		}
		botID := a.botUserID()
		if botID != "" && m.Author.ID == botID {
			return
		}

		msg := a.messageFromCreate(s, m, botID)
		resp := &channelResponder{
			session:   s,
			channelID: m.ChannelID,
		}
		go handlers.OnMessage(ctx, a, msg, resp)
	})

	a.session.AddHandler(func(s *discordgo.Session, i *discordgo.InteractionCreate) {
		if i == nil || i.Type != discordgo.InteractionApplicationCommand {
			return
		}
		if handlers.OnCommand == nil {
			return
		}

		data := i.ApplicationCommandData()
		cmdEvent := transport.CommandEvent{
			Message: a.messageFromInteraction(s, i),
			Name:    strings.ToLower(data.Name),
		}
		resp := &interactionResponder{
			session:     s,
			interaction: i.Interaction,
		}
		go handlers.OnCommand(ctx, a, cmdEvent, resp)
	})

	if err := a.session.Open(); err != nil {
		return fmt.Errorf("discord open session: %w", err)
	}
	log.Println("[discord] listening for events...")

	<-ctx.Done()
	log.Println("[discord] closing session...")
	return a.session.Close()
}

func (a *Adapter) syncSlashCommands(s *discordgo.Session, specs []transport.CommandSpec) {
	if s.State == nil || s.State.User == nil {
		log.Println("[discord] cannot register slash commands: missing state user")
		return
	}

	appID := s.State.User.ID
	for _, spec := range specs {
		cmd := &discordgo.ApplicationCommand{
			Name:        strings.ToLower(spec.Name),
			Description: spec.Description,
		}
		if _, err := s.ApplicationCommandCreate(appID, a.guildID, cmd); err != nil {
			log.Printf("[discord] failed to register slash command /%s: %v", spec.Name, err)
			continue
		}
		scope := "global"
		if a.guildID != "" {
			scope = "guild:" + a.guildID
		}
		log.Printf("[discord] registered slash command /%s (%s)", spec.Name, scope)
	}
}

func (a *Adapter) messageFromCreate(s *discordgo.Session, m *discordgo.MessageCreate, botID string) transport.IncomingMessage {
	isReplyToBot := false
	replyToMessageID := ""
	replyToText := ""
	if m.MessageReference != nil {
		replyToMessageID = m.MessageReference.MessageID
	}
	if m.ReferencedMessage != nil {
		if replyToMessageID == "" {
			replyToMessageID = m.ReferencedMessage.ID
		}
		replyToText = m.ReferencedMessage.Content
		if m.ReferencedMessage.Author != nil && botID != "" {
			isReplyToBot = m.ReferencedMessage.Author.ID == botID
		}
	}

	isDirectMention := false
	textWithoutMention := m.Content
	if botID != "" {
		plain := "<@" + botID + ">"
		nick := "<@!" + botID + ">"
		if strings.Contains(m.Content, plain) || strings.Contains(m.Content, nick) {
			isDirectMention = true
			textWithoutMention = strings.ReplaceAll(textWithoutMention, plain, " ")
			textWithoutMention = strings.ReplaceAll(textWithoutMention, nick, " ")
			textWithoutMention = strings.TrimSpace(textWithoutMention)
		}
	}

	guildID := m.GuildID
	channelID := m.ChannelID
	authorID := m.Author.ID
	isAdmin := func(_ context.Context) (bool, error) {
		return hasAdminPermission(s, guildID, channelID, authorID, 0)
	}

	ts := m.Timestamp
	if ts.IsZero() {
		ts = time.Now()
	}

	return transport.IncomingMessage{
		Platform:           platformName,
		ChatID:             m.ChannelID,
		ChatKey:            platformName + ":" + m.ChannelID,
		MessageID:          m.ID,
		ReplyToMessageID:   replyToMessageID,
		ReplyToText:        replyToText,
		SenderID:           m.Author.ID,
		SenderName:         m.Author.Username,
		Text:               m.Content,
		TextWithoutMention: textWithoutMention,
		Timestamp:          ts,
		IsReplyToBot:       isReplyToBot,
		IsDirectMention:    isDirectMention,
		IsAdmin:            isAdmin,
	}
}

func (a *Adapter) messageFromInteraction(s *discordgo.Session, i *discordgo.InteractionCreate) transport.IncomingMessage {
	var user *discordgo.User
	var memberPerms int64
	if i.Member != nil {
		user = i.Member.User
		memberPerms = i.Member.Permissions
	} else {
		user = i.User
	}

	senderID := ""
	senderName := ""
	if user != nil {
		senderID = user.ID
		senderName = user.Username
	}

	guildID := i.GuildID
	channelID := i.ChannelID
	isAdmin := func(_ context.Context) (bool, error) {
		return hasAdminPermission(s, guildID, channelID, senderID, memberPerms)
	}

	return transport.IncomingMessage{
		Platform:   platformName,
		ChatID:     channelID,
		ChatKey:    platformName + ":" + channelID,
		MessageID:  i.ID,
		SenderID:   senderID,
		SenderName: senderName,
		Text:       "/" + i.ApplicationCommandData().Name,
		Timestamp:  time.Now(),
		IsAdmin:    isAdmin,
	}
}

func hasAdminPermission(s *discordgo.Session, guildID, channelID, userID string, knownPerms int64) (bool, error) {
	if guildID == "" {
		return true, nil
	}
	if knownPerms&adminPermMask != 0 {
		return true, nil
	}
	if userID == "" {
		return false, nil
	}

	guild, err := s.Guild(guildID)
	if err == nil && guild != nil && guild.OwnerID == userID {
		return true, nil
	}

	perms, err := s.UserChannelPermissions(userID, channelID)
	if err != nil {
		return false, err
	}
	return perms&adminPermMask != 0, nil
}

func formatFetchMarkdown(stats transport.FetchStats) string {
	return fmt.Sprintf(
		"%s\n————————————————————\n**Время жизни:** %s\n**Движок ответов:** %s\n**Словарный запас:** %d фраз\n\n*Powered by [OpenSAI](https://github.com/z3nnix/openSAI)*",
		stats.InfoText,
		formatting.Duration(stats.Uptime),
		stats.EngineName,
		stats.PhraseCount,
	)
}

func splitMessage(text string, limit int) []string {
	runes := []rune(text)
	if len(runes) <= limit {
		return []string{text}
	}
	var chunks []string
	for len(runes) > 0 {
		end := limit
		if end > len(runes) {
			end = len(runes)
		}
		chunks = append(chunks, string(runes[:end]))
		runes = runes[end:]
	}
	return chunks
}

type channelResponder struct {
	session   *discordgo.Session
	channelID string
}

func (r *channelResponder) Reply(_ context.Context, out transport.OutgoingMessage) error {
	chunks := splitMessage(out.Text, maxMessageSize)
	for i, chunk := range chunks {
		send := &discordgo.MessageSend{Content: chunk}
		if i == 0 && out.ReplyToMessageID != "" {
			send.Reference = &discordgo.MessageReference{
				MessageID: out.ReplyToMessageID,
				ChannelID: r.channelID,
			}
		}
		if _, err := r.session.ChannelMessageSendComplex(r.channelID, send); err != nil {
			return err
		}
	}
	return nil
}

func (r *channelResponder) ReplyFetch(ctx context.Context, stats transport.FetchStats) error {
	return r.Reply(ctx, transport.OutgoingMessage{
		Text: formatFetchMarkdown(stats),
	})
}

func (r *channelResponder) SendTyping(_ context.Context) error {
	return r.session.ChannelTyping(r.channelID)
}

type interactionResponder struct {
	session     *discordgo.Session
	interaction *discordgo.Interaction
	mu          sync.Mutex
	responded   bool
}

func (r *interactionResponder) Reply(_ context.Context, out transport.OutgoingMessage) error {
	chunks := splitMessage(out.Text, maxMessageSize)
	for _, chunk := range chunks {
		if err := r.sendChunk(chunk); err != nil {
			return err
		}
	}
	return nil
}

func (r *interactionResponder) ReplyFetch(ctx context.Context, stats transport.FetchStats) error {
	return r.Reply(ctx, transport.OutgoingMessage{
		Text: formatFetchMarkdown(stats),
	})
}

func (r *interactionResponder) SendTyping(_ context.Context) error {
	return r.session.ChannelTyping(r.interaction.ChannelID)
}

func (r *interactionResponder) sendChunk(text string) error {
	r.mu.Lock()
	alreadyResponded := r.responded
	r.responded = true
	r.mu.Unlock()

	if !alreadyResponded {
		return r.session.InteractionRespond(r.interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: text,
			},
		})
	}

	_, err := r.session.FollowupMessageCreate(r.interaction, false, &discordgo.WebhookParams{
		Content: text,
	})
	return err
}
