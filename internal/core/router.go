package core

import (
	"context"
	"log"
	"strings"
	"time"

	"OpenSAI/internal/collector"
	"OpenSAI/internal/engines"
	"OpenSAI/internal/transport"
)

type Router struct {
	startTime     time.Time
	commandPrefix string
	registry      *Registry
	engine        engines.Engine
	limiter       *RateLimiter
	collector     collector.Collector
	isNeglected   func(chatKey string) bool
}

func NewRouter(startTime time.Time, commandPrefix string, registry *Registry, engine engines.Engine, limiter *RateLimiter) *Router {
	if commandPrefix == "" {
		commandPrefix = "/"
	}
	return &Router{
		startTime:     startTime,
		commandPrefix: commandPrefix,
		registry:      registry,
		engine:        engine,
		limiter:       limiter,
	}
}

func (r *Router) SetCollector(c collector.Collector, isNeglected func(chatKey string) bool) {
	r.collector = c
	r.isNeglected = isNeglected
}

func (r *Router) Handlers() transport.Handlers {
	return transport.Handlers{
		OnMessage: r.HandleMessage,
		OnCommand: r.HandleCommand,
	}
}

func (r *Router) CommandSpecs() []transport.CommandSpec {
	return r.registry.Specs()
}

func (r *Router) HandleMessage(ctx context.Context, adapter transport.Adapter, msg transport.IncomingMessage, resp transport.Responder) {
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("[%s] recovered from panic in message handler: %v", adapter.Name(), rec)
		}
	}()

	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return
	}
	msg.Text = text

	if !msg.Timestamp.IsZero() && msg.Timestamp.Before(r.startTime) {
		log.Printf("[%s] ignoring message sent before startup", adapter.Name())
		return
	}

	log.Printf("[%s][%s] %s", adapter.Name(), msg.SenderName, msg.Text)

	if !r.applyRateLimit(ctx, adapter.Name()) {
		return
	}

	if cmdEvent, ok := r.parseCommand(msg); ok {
		r.dispatchCommand(ctx, adapter, cmdEvent, resp)
		return
	}

	r.recordIncoming(adapter, msg)

	reply, shouldReply := r.engine.Process(msg)
	if !shouldReply {
		return
	}

	if err := resp.SendTyping(ctx); err != nil {
		log.Printf("[%s] send typing failed: %v", adapter.Name(), err)
	}

	if reply.TypingDelay > 0 {
		select {
		case <-ctx.Done():
			return
		case <-time.After(reply.TypingDelay):
		}
	}

	out := transport.OutgoingMessage{Text: reply.Text}
	if reply.ReplyToOriginal {
		out.ReplyToMessageID = msg.MessageID
	}
	if err := resp.Reply(ctx, out); err != nil {
		log.Printf("[%s] send reply failed: %v", adapter.Name(), err)
		return
	}

	r.recordOutgoing(adapter, msg, out)
}

func (r *Router) recordIncoming(adapter transport.Adapter, msg transport.IncomingMessage) {
	if r.collector == nil {
		return
	}
	if r.isNeglected != nil && r.isNeglected(msg.ChatKey) {
		return
	}
	recordText := msg.Text
	if msg.IsDirectMention {
		recordText = strings.TrimSpace(msg.TextWithoutMention)
	}
	if recordText == "" {
		return
	}
	ts := msg.Timestamp
	if ts.IsZero() {
		ts = time.Now()
	}
	if err := r.collector.Append(collector.Record{
		TS:        ts.Unix(),
		Platform:  adapter.Name(),
		ChatKey:   msg.ChatKey,
		MsgID:     msg.MessageID,
		ReplyToID: msg.ReplyToMessageID,
		SenderID:  msg.SenderID,
		IsBot:     false,
		Text:      recordText,
	}); err != nil {
		log.Printf("[%s] dataset append incoming failed: %v", adapter.Name(), err)
	}
}

func (r *Router) recordOutgoing(adapter transport.Adapter, msg transport.IncomingMessage, out transport.OutgoingMessage) {
	if r.collector == nil {
		return
	}
	if r.isNeglected != nil && r.isNeglected(msg.ChatKey) {
		return
	}
	if err := r.collector.Append(collector.Record{
		TS:        time.Now().Unix(),
		Platform:  adapter.Name(),
		ChatKey:   msg.ChatKey,
		ReplyToID: out.ReplyToMessageID,
		SenderID:  adapter.BotUsername(),
		IsBot:     true,
		Text:      out.Text,
		Engine:    r.engine.Name(),
	}); err != nil {
		log.Printf("[%s] dataset append outgoing failed: %v", adapter.Name(), err)
	}
}

func (r *Router) HandleCommand(ctx context.Context, adapter transport.Adapter, event transport.CommandEvent, resp transport.Responder) {
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("[%s] recovered from panic in command handler: %v", adapter.Name(), rec)
		}
	}()

	log.Printf("[%s][%s] /%s %s", adapter.Name(), event.Message.SenderName, event.Name, event.Args)

	if !r.applyRateLimit(ctx, adapter.Name()) {
		return
	}

	r.dispatchCommand(ctx, adapter, event, resp)
}

func (r *Router) dispatchCommand(ctx context.Context, adapter transport.Adapter, event transport.CommandEvent, resp transport.Responder) {
	if event.Target != "" {
		botName := adapter.BotUsername()
		if botName != "" && !strings.EqualFold(event.Target, botName) {
			return
		}
	}

	cmd, ok := r.registry.Lookup(event.Name)
	if !ok {
		return
	}

	if err := cmd.Execute(ctx, adapter, event, resp); err != nil {
		log.Printf("[%s] command /%s failed: %v", adapter.Name(), event.Name, err)
	}
}

func (r *Router) parseCommand(msg transport.IncomingMessage) (transport.CommandEvent, bool) {
	if !strings.HasPrefix(msg.Text, r.commandPrefix) {
		return transport.CommandEvent{}, false
	}

	body := strings.TrimPrefix(msg.Text, r.commandPrefix)
	if body == "" {
		return transport.CommandEvent{}, false
	}

	fields := strings.Fields(body)
	if len(fields) == 0 {
		return transport.CommandEvent{}, false
	}

	namePart := fields[0]
	target := ""
	if at := strings.IndexByte(namePart, '@'); at >= 0 {
		target = namePart[at+1:]
		namePart = namePart[:at]
	}

	args := ""
	if len(fields) > 1 {
		args = strings.TrimSpace(strings.TrimPrefix(body, fields[0]))
	}

	return transport.CommandEvent{
		Message: msg,
		Name:    strings.ToLower(namePart),
		Args:    args,
		Target:  target,
	}, true
}

func (r *Router) applyRateLimit(ctx context.Context, platform string) bool {
	if r.limiter == nil {
		return true
	}

	delay, ok := r.limiter.Allow(time.Now())
	if !ok {
		log.Printf("[%s] hard rate limit exceeded - skipping message", platform)
		return false
	}

	if delay > 0 {
		log.Printf("[%s] soft rate limit exceeded - delaying %v", platform, delay)
		select {
		case <-ctx.Done():
			return false
		case <-time.After(delay):
		}
	}
	return true
}
