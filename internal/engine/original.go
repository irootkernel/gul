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
	k := key(subject, id) + "\x00" + cursor + "\x00" + a.SHA256
	c := &e.originals
	c.mu.Lock()
	for i, v := range c.entries {
		if v.key == k {
			data := append([]byte(nil), v.data...)
			c.entries = append(append(c.entries[:i:i], c.entries[i+1:]...), v)
			c.mu.Unlock()
			return data, nil
		}
	}
	c.mu.Unlock()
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
	sum := sha256.Sum256(data)
	if uint64(len(data)) != a.Length || hex.EncodeToString(sum[:]) != a.SHA256 || !utf8.Valid(data) {
		clear(data)
		return nil, provider.ErrInvalid
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for (c.bytes+len(data) > provider.MaximumOriginal || len(c.entries) >= 1000) && len(c.entries) > 0 {
		old := c.entries[0]
		c.entries = c.entries[1:]
		c.bytes -= len(old.data)
		clear(old.data)
	}
	c.entries = append(c.entries, cachedOriginal{k, append([]byte(nil), data...)})
	c.bytes += len(data)
	return data, nil
}
