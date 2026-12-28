package engines

import (
	"fmt"
	"math/rand/v2"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"OpenSAI/internal/store"
	"OpenSAI/internal/transport"
)

type Reply struct {
	Text            string
	ReplyToOriginal bool
	TypingDelay     time.Duration
}

type Engine interface {
	Name() string
	Process(msg transport.IncomingMessage) (Reply, bool)
}

type LenkaOptions struct {
	Endpoint          string
	Timeout           time.Duration
	HistoryTurns      int
	MaxNewTokens      int
	Temperature       float64
	TopP              float64
	TopK              int
	RepetitionPenalty float64
	NoRepeatNgramSize int
	SchizoProb        float64
	SchizoTemp        float64
	FallbackToVocab   bool
}

type Deps struct {
	Names           map[string]bool
	Responses       []string
	Store           store.Store
	CommandPrefix   string
	TypingDelay     time.Duration
	RandomEvery     int
	HistorySize     int
	CaseInsensitive bool
	Lenka           LenkaOptions
}

type SharedState struct {
	mu           sync.Mutex
	messageCount int
	recent       []string
	historySize  int
}

func NewSharedState(historySize int) *SharedState {
	if historySize < 0 {
		historySize = 0
	}
	return &SharedState{
		historySize: historySize,
	}
}

func (s *SharedState) NextMessageCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messageCount++
	return s.messageCount
}

func (s *SharedState) PickUnique(pool []string) (string, bool) {
	if len(pool) == 0 {
		return "", false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if len(pool) == 1 {
		s.rememberLocked(pool[0])
		return pool[0], true
	}

	var candidates []string
	if len(pool) > len(s.recent)+16 {
		for i := 0; i < 16; i++ {
			pick := pool[rand.IntN(len(pool))]
			if !contains(s.recent, pick) {
				s.rememberLocked(pick)
				return pick, true
			}
		}
	}

	for _, item := range pool {
		if !contains(s.recent, item) {
			candidates = append(candidates, item)
		}
	}

	var pick string
	if len(candidates) > 0 {
		pick = candidates[rand.IntN(len(candidates))]
	} else {
		pick = pool[rand.IntN(len(pool))]
	}

	s.rememberLocked(pick)
	return pick, true
}

func (s *SharedState) Remember(phrase string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rememberLocked(phrase)
}

func (s *SharedState) rememberLocked(phrase string) {
	if s.historySize <= 0 {
		return
	}
	s.recent = append(s.recent, phrase)
	if len(s.recent) > s.historySize {
		s.recent = s.recent[len(s.recent)-s.historySize:]
	}
}

func contains(slice []string, item string) bool {
	for _, s := range slice {
		if s == item {
			return true
		}
	}
	return false
}

func MatchExactName(text string, names map[string]bool, caseInsensitive bool) bool {
	if caseInsensitive {
		return names[strings.ToLower(text)]
	}
	return names[text]
}

func MatchNameSubstring(text string, names map[string]bool, caseInsensitive bool) bool {
	haystack := text
	if caseInsensitive {
		haystack = strings.ToLower(text)
	}
	for name := range names {
		if name == "" {
			continue
		}
		needle := name
		if caseInsensitive {
			needle = strings.ToLower(name)
		}
		if strings.Contains(haystack, needle) {
			return true
		}
	}
	return false
}

func StripMentionsAndNames(msg transport.IncomingMessage, names map[string]bool, caseInsensitive bool) (cleaned string, triggered bool) {
	text := strings.TrimSpace(msg.Text)
	if msg.IsDirectMention {
		triggered = true
		text = strings.TrimSpace(msg.TextWithoutMention)
	}

	if len(names) > 0 && text != "" {
		nameList := make([]string, 0, len(names))
		for name := range names {
			if name != "" {
				nameList = append(nameList, name)
			}
		}
		sort.Slice(nameList, func(i, j int) bool {
			return len([]rune(nameList[i])) > len([]rune(nameList[j]))
		})

		for _, name := range nameList {
			if updated, removed := stripTokenRunes(text, name, caseInsensitive); removed {
				triggered = true
				text = updated
			}
		}
	}

	if !triggered {
		return text, false
	}

	text = strings.TrimFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	text = strings.Join(strings.Fields(text), " ")
	if !hasWordChars(text) {
		return "", true
	}
	return text, true
}

func stripTokenRunes(text, token string, caseInsensitive bool) (string, bool) {
	textRunes := []rune(text)
	tokenRunes := []rune(token)
	if len(tokenRunes) == 0 || len(textRunes) < len(tokenRunes) {
		return text, false
	}

	cmpText := textRunes
	cmpToken := tokenRunes
	if caseInsensitive {
		cmpText = make([]rune, len(textRunes))
		for i, r := range textRunes {
			cmpText[i] = unicode.ToLower(r)
		}
		cmpToken = make([]rune, len(tokenRunes))
		for i, r := range tokenRunes {
			cmpToken[i] = unicode.ToLower(r)
		}
	}

	tLen := len(cmpToken)
	var out []rune
	removed := false
	for i := 0; i < len(textRunes); {
		if i+tLen <= len(cmpText) && runesMatch(cmpText[i:i+tLen], cmpToken) {
			out = append(out, ' ')
			i += tLen
			removed = true
			continue
		}
		out = append(out, textRunes[i])
		i++
	}
	if !removed {
		return text, false
	}
	return strings.TrimSpace(string(out)), true
}

func runesMatch(a, b []rune) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func hasWordChars(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

func FindMostSimilarWord(vocabulary []string, input string) (string, bool) {
	if len(vocabulary) == 0 {
		return "", false
	}

	inRunes := []rune(strings.ToLower(input))
	inLen := len(inRunes)
	minDist := -1
	best := ""

	var wordBuf []rune
	var prev []int
	var curr []int

	for _, word := range vocabulary {
		wordBuf = wordBuf[:0]
		for _, r := range word {
			wordBuf = append(wordBuf, unicode.ToLower(r))
		}
		wLen := len(wordBuf)

		if minDist >= 0 {
			diff := wLen - inLen
			if diff < 0 {
				diff = -diff
			}
			if diff >= minDist {
				continue
			}
		}

		if cap(prev) < wLen+1 {
			prev = make([]int, wLen+1)
			curr = make([]int, wLen+1)
		} else {
			prev = prev[:wLen+1]
			curr = curr[:wLen+1]
		}

		dist := levenshteinBuffered(inRunes, wordBuf, prev, curr)
		if minDist == -1 || dist < minDist {
			minDist = dist
			best = word
			if minDist == 0 {
				break
			}
		}
	}
	return best, true
}

func LevenshteinRunes(a, b []rune) int {
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	return levenshteinBuffered(a, b, prev, curr)
}

func levenshteinBuffered(a, b []rune, prev, curr []int) int {
	al := len(a)
	bl := len(b)
	if al == 0 {
		return bl
	}
	if bl == 0 {
		return al
	}

	for j := 0; j <= bl; j++ {
		prev[j] = j
	}

	for i := 1; i <= al; i++ {
		curr[0] = i
		ai := a[i-1]
		for j := 1; j <= bl; j++ {
			cost := 0
			if ai != b[j-1] {
				cost = 1
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			curr[j] = min(del, min(ins, sub))
		}
		prev, curr = curr, prev
	}
	return prev[bl]
}

func New(name string, deps Deps) (Engine, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "stupidv1", "stupid":
		return NewStupidV1(deps), nil
	case "embeddingsv1", "embeddings":
		return NewEmbeddingsV1(deps), nil
	case "lenkav1", "lenka":
		return NewLenkaV1(deps), nil
	default:
		return nil, fmt.Errorf("unknown engine %q (available: stupidV1, embeddingsV1, lenkaV1)", name)
	}
}
