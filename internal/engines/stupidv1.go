package engines

import (
	"log"
	"strings"

	"OpenSAI/internal/transport"
)

const stupidEngineName = "StupidV1"

type StupidV1 struct {
	deps  Deps
	state *SharedState
}

func NewStupidV1(deps Deps) *StupidV1 {
	return &StupidV1{
		deps:  deps,
		state: NewSharedState(deps.HistorySize),
	}
}

func (e *StupidV1) Name() string {
	return stupidEngineName
}

func (e *StupidV1) Process(msg transport.IncomingMessage) (Reply, bool) {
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
		if pick, ok := e.state.PickUnique(vocab); ok {
			return Reply{
				Text:            pick,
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
			log.Printf("[%s] append phrase error: %v", stupidEngineName, err)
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
