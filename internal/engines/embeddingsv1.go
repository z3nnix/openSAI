package engines

import (
	"log"
	"strings"

	"OpenSAI/internal/transport"
)

const embeddingsEngineName = "EmbeddingsV1"

type EmbeddingsV1 struct {
	deps  Deps
	state *SharedState
}

func NewEmbeddingsV1(deps Deps) *EmbeddingsV1 {
	return &EmbeddingsV1{
		deps:  deps,
		state: NewSharedState(deps.HistorySize),
	}
}

func (e *EmbeddingsV1) Name() string {
	return embeddingsEngineName
}

func (e *EmbeddingsV1) Process(msg transport.IncomingMessage) (Reply, bool) {
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return Reply{}, false
	}

	vocab := e.deps.Store.Vocab(msg.ChatKey)

	cleaned, triggered := StripMentionsAndNames(msg, e.deps.Names, e.deps.CaseInsensitive)
	if triggered {
		if cleaned == "" {
			if pick, ok := e.state.PickUnique(e.deps.Responses); ok {
				return Reply{
					Text:            pick,
					ReplyToOriginal: true,
					TypingDelay:     e.deps.TypingDelay,
				}, true
			}
			return Reply{}, false
		}

		if similar, ok := FindMostSimilarWord(vocab, cleaned); ok {
			e.state.Remember(similar)
			return Reply{
				Text:            similar,
				ReplyToOriginal: true,
				TypingDelay:     e.deps.TypingDelay,
			}, true
		}
		if pick, ok := e.state.PickUnique(e.deps.Responses); ok {
			return Reply{
				Text:            pick,
				ReplyToOriginal: true,
				TypingDelay:     e.deps.TypingDelay,
			}, true
		}
		return Reply{}, false
	}

	if !strings.HasPrefix(text, e.deps.CommandPrefix) {
		if err := e.deps.Store.AppendPhrase(msg.ChatKey, text); err != nil {
			log.Printf("[%s] append phrase error: %v", embeddingsEngineName, err)
		}
	}

	count := e.state.NextMessageCount()

	if e.deps.RandomEvery > 0 && count%e.deps.RandomEvery == 0 {
		if pick, ok := e.state.PickUnique(vocab); ok {
			return Reply{
				Text:            pick,
				ReplyToOriginal: true,
				TypingDelay:     e.deps.TypingDelay,
			}, true
		}
	}

	if msg.IsReplyToBot {
		if pick, ok := e.state.PickUnique(vocab); ok {
			return Reply{
				Text:            pick,
				ReplyToOriginal: true,
				TypingDelay:     e.deps.TypingDelay,
			}, true
		}
	}

	return Reply{}, false
}
