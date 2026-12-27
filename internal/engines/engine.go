package engines

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"OpenSAI/internal/store"
	"OpenSAI/internal/transport"
)

// Reply describes the response produced by an engine.
type Reply struct {
	Text            string
	ReplyToOriginal bool
	TypingDelay     time.Duration
}

// Engine processes non-command chat messages and optionally returns a reply.
type Engine interface {
	Name() string
	Process(msg transport.IncomingMessage) (Reply, bool)
}

// Deps supplies shared configuration and global state dependencies to engines.
type Deps struct {
	Names           map[string]bool
	Responses       []string
	Store           store.Store
	CommandPrefix   string
	TypingDelay     time.Duration
	RandomEvery     int
	HistorySize     int
	CaseInsensitive bool
}

// SharedState tracks global message count and recent replies across all
// connected transports in a thread-safe manner.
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

// PickUnique selects a random element from pool while trying to avoid recently
// sent phrases. It never loops infinitely even when len(pool) <= historySize.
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
	// Fast path: sample randomly up to 16 times for large vocabularies.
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

// MatchExactName checks whether text matches one of the configured bot names.
func MatchExactName(text string, names map[string]bool, caseInsensitive bool) bool {
	if caseInsensitive {
		return names[strings.ToLower(text)]
	}
	return names[text]
}

// MatchNameSubstring checks whether text contains any configured bot name.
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

// FindMostSimilarWord returns the vocabulary entry with the smallest rune-based
// Levenshtein distance to input.
func FindMostSimilarWord(vocabulary []string, input string) (string, bool) {
	if len(vocabulary) == 0 {
		return "", false
	}

	inRunes := []rune(strings.ToLower(input))
	minDist := -1
	best := ""

	for _, word := range vocabulary {
		dist := LevenshteinRunes(inRunes, []rune(strings.ToLower(word)))
		if minDist == -1 || dist < minDist {
			minDist = dist
			best = word
		}
	}
	return best, true
}

// LevenshteinRunes computes edit distance on Unicode code points.
func LevenshteinRunes(a, b []rune) int {
	al := len(a)
	bl := len(b)
	if al == 0 {
		return bl
	}
	if bl == 0 {
		return al
	}

	prev := make([]int, bl+1)
	curr := make([]int, bl+1)
	for j := 0; j <= bl; j++ {
		prev[j] = j
	}

	for i := 1; i <= al; i++ {
		curr[0] = i
		for j := 1; j <= bl; j++ {
			cost := 0
			if a[i-1] != b[j-1] {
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

// New constructs an engine by name using the registry.
func New(name string, deps Deps) (Engine, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "stupidv1", "stupid":
		return NewStupidV1(deps), nil
	case "embeddingsv1", "embeddings":
		return NewEmbeddingsV1(deps), nil
	default:
		return nil, fmt.Errorf("unknown engine %q (available: stupidV1, embeddingsV1)", name)
	}
}
