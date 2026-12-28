package collector

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type Record struct {
	TS        int64  `json:"ts"`
	Platform  string `json:"platform"`
	ChatKey   string `json:"chat_key"`
	MsgID     string `json:"msg_id,omitempty"`
	ReplyToID string `json:"reply_to_id,omitempty"`
	SenderID  string `json:"sender_id,omitempty"`
	IsBot     bool   `json:"is_bot"`
	Text      string `json:"text"`
	Engine    string `json:"engine,omitempty"`
}

type Collector interface {
	Append(rec Record) error
	Close() error
}

type JSONL struct {
	path      string
	blocklist []string

	mu   sync.Mutex
	file *os.File
}

func NewJSONL(path string, blocklist []string) (*JSONL, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, fmt.Errorf("dataset path is empty")
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create dataset dir %q: %w", dir, err)
		}
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open dataset file %q: %w", path, err)
	}
	return &JSONL{
		path:      path,
		blocklist: blocklist,
		file:      f,
	}, nil
}

func (c *JSONL) Append(rec Record) error {
	rec.Text = strings.TrimSpace(rec.Text)
	if rec.Text == "" {
		return nil
	}
	for _, banned := range c.blocklist {
		if banned != "" && strings.Contains(rec.Text, banned) {
			return nil
		}
	}

	line, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	line = append(line, '\n')

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.file == nil {
		return fmt.Errorf("dataset file %q is closed", c.path)
	}
	_, err = c.file.Write(line)
	return err
}

func (c *JSONL) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.file == nil {
		return nil
	}
	err := c.file.Close()
	c.file = nil
	return err
}
