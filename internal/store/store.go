package store

import (
	"bufio"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Store abstracts vocabulary and per-chat isolation (amnesia) persistence.
type Store interface {
	Vocab(chatKey string) []string
	VocabCount() int
	AppendPhrase(chatKey, phrase string) error
	IsNeglected(chatKey string) bool
	ToggleNeglected(chatKey string) (added bool, err error)
	Reload() error
}

// FileStore keeps the global vocabulary and neglected chat list in memory
// while persisting changes safely to disk.
type FileStore struct {
	vocabPath     string
	neglectedPath string
	localDictsDir string
	blocklist     []string

	mu         sync.RWMutex
	global     []string
	neglected  map[string]bool
	localCache map[string][]string
}

func NewFileStore(vocabPath, neglectedPath, localDictsDir string, blocklist []string) (*FileStore, error) {
	s := &FileStore{
		vocabPath:     vocabPath,
		neglectedPath: neglectedPath,
		localDictsDir: localDictsDir,
		blocklist:     blocklist,
		neglected:     make(map[string]bool),
		localCache:    make(map[string][]string),
	}
	if err := s.Reload(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *FileStore) Reload() error {
	global, err := readLinesIfExists(s.vocabPath)
	if err != nil {
		return fmt.Errorf("load vocabulary %q: %w", s.vocabPath, err)
	}

	neglectedLines, err := readLinesIfExists(s.neglectedPath)
	if err != nil {
		return fmt.Errorf("load neglected list %q: %w", s.neglectedPath, err)
	}

	neglected := make(map[string]bool, len(neglectedLines))
	for _, line := range neglectedLines {
		neglected[normalizeChatKey(line)] = true
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.global = global
	s.neglected = neglected
	s.localCache = make(map[string][]string)

	return nil
}

func (s *FileStore) VocabCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.global)
}

func (s *FileStore) Vocab(chatKey string) []string {
	key := normalizeChatKey(chatKey)

	s.mu.RLock()
	isNeglected := s.neglected[key]
	if !isNeglected {
		vocab := s.global
		s.mu.RUnlock()
		return vocab
	}
	cached, ok := s.localCache[key]
	s.mu.RUnlock()

	if ok {
		return cached
	}

	localPath := s.localDictPath(key)
	lines, err := readLinesIfExists(localPath)
	if err != nil {
		log.Printf("error reading local dictionary %s: %v", localPath, err)
		return nil
	}

	s.mu.Lock()
	s.localCache[key] = lines
	s.mu.Unlock()
	return lines
}

func (s *FileStore) AppendPhrase(chatKey, phrase string) error {
	phrase = strings.TrimSpace(phrase)
	if phrase == "" {
		return nil
	}
	for _, banned := range s.blocklist {
		if banned != "" && strings.Contains(phrase, banned) {
			return nil
		}
	}

	key := normalizeChatKey(chatKey)

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.neglected[key] {
		if err := os.MkdirAll(s.localDictsDir, 0o755); err != nil {
			return fmt.Errorf("create local dicts dir %q: %w", s.localDictsDir, err)
		}
		path := s.localDictPath(key)
		if err := appendLine(path, phrase); err != nil {
			return err
		}
		s.localCache[key] = append(s.localCache[key], phrase)
		return nil
	}

	if dir := filepath.Dir(s.vocabPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create vocab dir %q: %w", dir, err)
		}
	}
	if err := appendLine(s.vocabPath, phrase); err != nil {
		return err
	}
	s.global = append(s.global, phrase)
	return nil
}

func (s *FileStore) IsNeglected(chatKey string) bool {
	key := normalizeChatKey(chatKey)
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.neglected[key]
}

func (s *FileStore) ToggleNeglected(chatKey string) (bool, error) {
	key := normalizeChatKey(chatKey)

	s.mu.Lock()
	defer s.mu.Unlock()

	var added bool
	if s.neglected[key] {
		delete(s.neglected, key)
		delete(s.localCache, key)
		added = false
	} else {
		s.neglected[key] = true
		added = true
	}

	if err := s.writeNeglectedLocked(); err != nil {
		// Roll back in-memory state if persistence failed.
		if added {
			delete(s.neglected, key)
		} else {
			s.neglected[key] = true
		}
		return false, err
	}

	return added, nil
}

func (s *FileStore) writeNeglectedLocked() error {
	keys := make([]string, 0, len(s.neglected))
	for k := range s.neglected {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	if dir := filepath.Dir(s.neglectedPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}

	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte('\n')
	}

	tmpPath := s.neglectedPath + ".tmp"
	if err := os.WriteFile(tmpPath, []byte(b.String()), 0o644); err != nil {
		return err
	}
	return os.Rename(tmpPath, s.neglectedPath)
}

func (s *FileStore) localDictPath(chatKey string) string {
	safe := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, chatKey)
	return filepath.Join(s.localDictsDir, safe+".txt")
}

// normalizeChatKey maps legacy bare IDs (without platform prefix) to telegram:<id>.
func normalizeChatKey(chatKey string) string {
	chatKey = strings.TrimSpace(chatKey)
	if chatKey == "" {
		return ""
	}
	if strings.Contains(chatKey, ":") {
		return chatKey
	}
	return "telegram:" + chatKey
}

func readLinesIfExists(path string) ([]string, error) {
	file, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer file.Close()

	var lines []string
	scanner := bufio.NewScanner(file)
	// Allow long chat messages up to 1 MB per line.
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" {
			lines = append(lines, line)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return lines, nil
}

func appendLine(path, line string) error {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open %q: %w", path, err)
	}
	defer file.Close()

	if _, err := file.WriteString(line + "\n"); err != nil {
		return fmt.Errorf("write %q: %w", path, err)
	}
	return nil
}
