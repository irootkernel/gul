package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
	"unicode/utf8"

	"github.com/rootkernel/gul/internal/provider"
)

type cachedOriginal struct {
	key  string
	data []byte
}
type originalCache struct {
	mu      sync.Mutex
	entries []cachedOriginal
	bytes   int
}

func (c *originalCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, v := range c.entries {
		clear(v.data)
	}
	c.entries = nil
	c.bytes = 0
}

// recent is called while the cache is locked.
func (c *originalCache) recent(key string) ([]byte, bool) {
	for i, entry := range c.entries {
		if entry.key == key {
			copy(c.entries[i:], c.entries[i+1:])
			c.entries[len(c.entries)-1] = entry
			return entry.data, true
		}
	}
	return nil, false
}

func (c *originalCache) get(key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	data, ok := c.recent(key)
	return append([]byte(nil), data...), ok
}

func (c *originalCache) put(key string, data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.recent(key); ok {
		return
	}
	for c.bytes+len(data) > provider.MaximumOriginal || len(c.entries) >= 1000 {
		old := c.entries[0]
		c.entries[0] = cachedOriginal{}
		c.entries = c.entries[1:]
		c.bytes -= len(old.data)
		clear(old.data)
	}
	c.entries = append(c.entries, cachedOriginal{key, append([]byte(nil), data...)})
	c.bytes += len(data)
}

func originalKey(subject, id, cursor, digest string) string {
	return key(subject, id) + "\x00" + cursor + "\x00" + digest
}

func verifiedOriginal(a provider.Artifact, data []byte) bool {
	if uint64(len(data)) != a.Length || a.Length > provider.MaximumOriginal || !utf8.Valid(data) {
		return false
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]) == a.SHA256
}

func (e *Engine) Original(ctx context.Context, subject, id, cursor string) ([]byte, error) {
	page, err := e.Repo.Conversation(ctx, subject, id, "", "", 100)
	if err != nil {
		return nil, err
	}
	var item *provider.Item
	for {
		for i := range page.Items {
			if page.Items[i].Cursor == cursor {
				v := page.Items[i]
				item = &v
				break
			}
		}
		if item != nil || page.Before == "" {
			break
		}
		page, err = e.Repo.Conversation(ctx, subject, id, page.Before, "", 100)
		if err != nil {
			return nil, err
		}
	}
	if item == nil {
		item, err = e.closedEntry(ctx, subject, id, cursor)
		if err != nil {
			return nil, err
		}
	}
	if item.Artifact == nil {
		return []byte(item.Text), nil
	}
	a := *item.Artifact
	if a.Length > provider.MaximumOriginal {
		return nil, provider.ErrInvalid
	}
	k := originalKey(subject, id, cursor, a.SHA256)
	if data, ok := e.originals.get(k); ok {
		return data, nil
	}
	binding, err := e.Repo.Binding(ctx, subject, id)
	if err != nil {
		return nil, err
	}
	p, authority := e.ports()
	if p == nil || authority == nil {
		return nil, errors.New("read provider unavailable")
	}
	bound, err := authority.Resolve(ctx, binding)
	if err != nil {
		return nil, err
	}
	data, err := p.ReadOriginal(ctx, bound, a)
	if err != nil {
		return nil, err
	}
	if !verifiedOriginal(a, data) {
		clear(data)
		return nil, provider.ErrInvalid
	}
	e.originals.put(k, data)
	return data, nil
}
