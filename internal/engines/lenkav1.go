package engines

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"OpenSAI/internal/transport"
)

const (
	lenkaEngineName      = "LenkaV1"
	defaultLenkaEndpoint = "http://127.0.0.1:8000/generate"
	defaultLenkaTimeout  = 5 * time.Second
	defaultLenkaHistory  = 3
)

var (
	lenkaURLRe     = regexp.MustCompile(`(?i)(?:https?://|www\.|t\.me/)\S*`)
	lenkaMentionRe = regexp.MustCompile(`@\w+`)
	lenkaStopSeqs  = []string{"@@ПЕРВЫЙ@@", "@@ВТОРОЙ@@", "</s>", "<|endoftext|>"}
)

type lenkaRequest struct {
	History           []string `json:"history"`
	MaxNewTokens      int      `json:"max_new_tokens"`
	Temperature       float64  `json:"temperature"`
	TopP              float64  `json:"top_p"`
	TopK              int      `json:"top_k"`
	RepetitionPenalty float64  `json:"repetition_penalty"`
	NoRepeatNgramSize int      `json:"no_repeat_ngram_size"`
	SchizoProb        float64  `json:"schizo_prob"`
	SchizoTemp        float64  `json:"schizo_temp"`
}

type lenkaResponse struct {
	Reply  string `json:"reply"`
	Schizo bool   `json:"schizo"`
}

type llamaCompletionRequest struct {
	Prompt        string   `json:"prompt"`
	NPredict      int      `json:"n_predict"`
	Temperature   float64  `json:"temperature"`
	TopP          float64  `json:"top_p"`
	TopK          int      `json:"top_k"`
	RepeatPenalty float64  `json:"repeat_penalty"`
	Stop          []string `json:"stop"`
}

type llamaCompletionResponse struct {
	Content string `json:"content"`
}

type LenkaV1 struct {
	deps     Deps
	opts     LenkaOptions
	endpoint string
	client   *http.Client
	state    *SharedState

	mu      sync.Mutex
	history map[string][]string
}

func NewLenkaV1(deps Deps) *LenkaV1 {
	opts := normalizeLenkaOptions(deps.Lenka)
	return &LenkaV1{
		deps:     deps,
		opts:     opts,
		endpoint: normalizeLenkaEndpoint(opts.Endpoint),
		client:   &http.Client{Timeout: opts.Timeout},
		state:    NewSharedState(deps.HistorySize),
		history:  make(map[string][]string),
	}
}

func normalizeLenkaOptions(opts LenkaOptions) LenkaOptions {
	if strings.TrimSpace(opts.Endpoint) == "" {
		opts.Endpoint = defaultLenkaEndpoint
	}
	if opts.Timeout <= 0 {
		opts.Timeout = defaultLenkaTimeout
	}
	if opts.HistoryTurns <= 0 {
		opts.HistoryTurns = defaultLenkaHistory
	}
	if opts.MaxNewTokens <= 0 {
		opts.MaxNewTokens = 40
	}
	if opts.Temperature <= 0 {
		opts.Temperature = 1.1
	}
	if opts.TopP <= 0 {
		opts.TopP = 0.92
	}
	if opts.TopK <= 0 {
		opts.TopK = 40
	}
	if opts.RepetitionPenalty <= 0 {
		opts.RepetitionPenalty = 1.18
	}
	if opts.NoRepeatNgramSize < 0 {
		opts.NoRepeatNgramSize = 2
	}
	if opts.SchizoProb < 0 {
		opts.SchizoProb = 0
	} else if opts.SchizoProb > 1 {
		opts.SchizoProb = 1
	}
	if opts.SchizoTemp <= 0 {
		opts.SchizoTemp = 1.35
	}
	return opts
}

func normalizeLenkaEndpoint(raw string) string {
	endpoint := strings.TrimSpace(raw)
	if endpoint == "" {
		return defaultLenkaEndpoint
	}
	endpoint = strings.TrimRight(endpoint, "/")
	if strings.HasSuffix(endpoint, "/generate") || strings.HasSuffix(endpoint, "/completion") {
		return endpoint
	}
	return endpoint + "/generate"
}

func (e *LenkaV1) Name() string {
	return lenkaEngineName
}

func (e *LenkaV1) Process(msg transport.IncomingMessage) (Reply, bool) {
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return Reply{}, false
	}

	cleaned, triggered := StripMentionsAndNames(msg, e.deps.Names, e.deps.CaseInsensitive)
	isCommand := strings.HasPrefix(text, e.deps.CommandPrefix)

	if !triggered && !isCommand && e.deps.Store != nil {
		if err := e.deps.Store.AppendPhrase(msg.ChatKey, text); err != nil {
			log.Printf("[%s] append phrase error: %v", lenkaEngineName, err)
		}
	}

	entryText := text
	if triggered {
		entryText = cleaned
	}

	if !isCommand && entryText != "" {
		e.appendHistory(msg.ChatKey, entryText)
	}

	count := e.state.NextMessageCount()
	shouldReply := triggered || msg.IsReplyToBot || (e.deps.RandomEvery > 0 && count%e.deps.RandomEvery == 0)
	if !shouldReply {
		return Reply{}, false
	}

	if triggered && cleaned == "" {
		if pick, ok := e.state.PickUnique(e.deps.Responses); ok {
			e.appendHistory(msg.ChatKey, pick)
			return Reply{
				Text:            pick,
				ReplyToOriginal: true,
				TypingDelay:     e.deps.TypingDelay,
			}, true
		}
	}

	hist := e.snapshotHistory(msg.ChatKey)
	if len(hist) > 0 {
		reply, err := e.generate(hist)
		if err != nil {
			log.Printf("[%s] generate error: %v", lenkaEngineName, err)
		} else if reply != "" {
			e.appendHistory(msg.ChatKey, reply)
			e.state.Remember(reply)
			return Reply{
				Text:            reply,
				ReplyToOriginal: true,
				TypingDelay:     e.deps.TypingDelay,
			}, true
		}
	}

	return e.fallback(msg.ChatKey, cleaned, triggered)
}

func (e *LenkaV1) appendHistory(chatKey, line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	h := append(e.history[chatKey], line)
	if len(h) > e.opts.HistoryTurns {
		h = h[len(h)-e.opts.HistoryTurns:]
	}
	copied := make([]string, len(h))
	copy(copied, h)
	e.history[chatKey] = copied
}

func (e *LenkaV1) snapshotHistory(chatKey string) []string {
	e.mu.Lock()
	defer e.mu.Unlock()

	h := e.history[chatKey]
	if len(h) == 0 {
		return nil
	}
	out := make([]string, len(h))
	copy(out, h)
	return out
}

func (e *LenkaV1) generate(history []string) (string, error) {
	if strings.HasSuffix(e.endpoint, "/completion") {
		return e.generateLlama(history)
	}
	payload := lenkaRequest{
		History:           history,
		MaxNewTokens:      e.opts.MaxNewTokens,
		Temperature:       e.opts.Temperature,
		TopP:              e.opts.TopP,
		TopK:              e.opts.TopK,
		RepetitionPenalty: e.opts.RepetitionPenalty,
		NoRepeatNgramSize: e.opts.NoRepeatNgramSize,
		SchizoProb:        e.opts.SchizoProb,
		SchizoTemp:        e.opts.SchizoTemp,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	ctx, cancel := context.WithTimeout(context.Background(), e.opts.Timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := e.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected status %d", resp.StatusCode)
	}

	var parsed lenkaResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", err
	}

	return cleanLenkaReply(parsed.Reply), nil
}

func (e *LenkaV1) generateLlama(history []string) (string, error) {
	prompt := buildLenkaPrompt(history)
	temp := e.opts.Temperature
	topP := e.opts.TopP
	if e.opts.SchizoProb > 0 && rand.Float64() < e.opts.SchizoProb {
		temp = e.opts.SchizoTemp
		topP = 0.96
	}

	payload := llamaCompletionRequest{
		Prompt:        prompt,
		NPredict:      e.opts.MaxNewTokens,
		Temperature:   temp,
		TopP:          topP,
		TopK:          e.opts.TopK,
		RepeatPenalty: e.opts.RepetitionPenalty,
		Stop:          lenkaStopSeqs,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	ctx, cancel := context.WithTimeout(context.Background(), e.opts.Timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := e.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected status %d", resp.StatusCode)
	}

	var parsed llamaCompletionResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", err
	}

	return cleanLenkaReply(parsed.Content), nil
}

func buildLenkaPrompt(history []string) string {
	trimmed := history
	if len(trimmed) > 3 {
		trimmed = trimmed[len(trimmed)-3:]
	}
	if len(trimmed)%2 == 0 {
		trimmed = trimmed[1:]
	}
	parts := make([]string, 0, len(trimmed)+1)
	for idx, turn := range trimmed {
		tag := "@@ПЕРВЫЙ@@"
		if idx%2 == 1 {
			tag = "@@ВТОРОЙ@@"
		}
		parts = append(parts, tag+" "+strings.TrimSpace(turn))
	}
	parts = append(parts, "@@ВТОРОЙ@@")
	return strings.Join(parts, " ")
}

func cleanLenkaReply(text string) string {
	for _, stop := range lenkaStopSeqs {
		if idx := strings.Index(text, stop); idx >= 0 {
			text = text[:idx]
		}
	}
	text = lenkaURLRe.ReplaceAllString(text, "")
	text = lenkaMentionRe.ReplaceAllString(text, "")
	return strings.Join(strings.Fields(text), " ")
}

func (e *LenkaV1) fallback(chatKey, cleaned string, triggered bool) (Reply, bool) {
	if e.opts.FallbackToVocab && e.deps.Store != nil {
		vocab := e.deps.Store.Vocab(chatKey)
		if triggered && cleaned != "" {
			if similar, ok := FindMostSimilarWord(vocab, cleaned); ok {
				e.appendHistory(chatKey, similar)
				e.state.Remember(similar)
				return Reply{
					Text:            similar,
					ReplyToOriginal: true,
					TypingDelay:     e.deps.TypingDelay,
				}, true
			}
		}
		if pick, ok := e.state.PickUnique(vocab); ok {
			e.appendHistory(chatKey, pick)
			return Reply{
				Text:            pick,
				ReplyToOriginal: true,
				TypingDelay:     e.deps.TypingDelay,
			}, true
		}
	}

	if pick, ok := e.state.PickUnique(e.deps.Responses); ok {
		e.appendHistory(chatKey, pick)
		return Reply{
			Text:            pick,
			ReplyToOriginal: true,
			TypingDelay:     e.deps.TypingDelay,
		}, true
	}

	return Reply{}, false
}
