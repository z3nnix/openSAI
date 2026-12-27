package console

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"strconv"
	"time"

	"OpenSAI/internal/transport"
	"OpenSAI/pkg/formatting"
)

const platformName = "console"

type Adapter struct {
	username string
}

func New() *Adapter {
	return &Adapter{username: "local-console"}
}

func (a *Adapter) Name() string {
	return platformName
}

func (a *Adapter) BotUsername() string {
	return a.username
}

func (a *Adapter) Start(ctx context.Context, _ []transport.CommandSpec, handlers transport.Handlers) error {
	log.Println("[console] interactive mode started (type messages and press Enter)")

	lines := make(chan string)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
	}()

	msgID := 0
	for {
		select {
		case <-ctx.Done():
			return nil
		case text, ok := <-lines:
			if !ok {
				return nil
			}
			msgID++
			msg := transport.IncomingMessage{
				Platform:   platformName,
				ChatID:     "local",
				ChatKey:    platformName + ":local",
				MessageID:  strconv.Itoa(msgID),
				SenderID:   "local-user",
				SenderName: "local",
				Text:       text,
				Timestamp:  time.Now(),
				IsAdmin: func(_ context.Context) (bool, error) {
					return true, nil
				},
			}
			handlers.OnMessage(ctx, a, msg, &responder{})
		}
	}
}

type responder struct{}

func (r *responder) Reply(_ context.Context, out transport.OutgoingMessage) error {
	fmt.Printf("bot> %s\n", out.Text)
	return nil
}

func (r *responder) ReplyFetch(_ context.Context, stats transport.FetchStats) error {
	fmt.Printf(
		"bot> %s\n————————————————————\nВремя жизни: %s\nДвижок ответов: %s\nСловарный запас: %d фраз\n",
		stats.InfoText,
		formatting.Duration(stats.Uptime),
		stats.EngineName,
		stats.PhraseCount,
	)
	return nil
}

func (r *responder) SendTyping(_ context.Context) error {
	return nil
}
