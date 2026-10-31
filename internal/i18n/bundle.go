package i18n

import (
	"embed"
	"encoding/json"
	"io/fs"
	"strings"
	"sync"
)

//go:embed locales/*.json
var defaultLocalesFS embed.FS

// Bundle manages multi-language translation dictionaries merged from core and modules.
type Bundle struct {
	mu          sync.RWMutex
	messages    map[string]map[string]string // lang -> key -> translation
	defaultLang string
}

// NewBundle creates a new i18n Bundle with default embedded platform locales.
func NewBundle(defaultLang string) *Bundle {
	if defaultLang == "" {
		defaultLang = "ko"
	}
	b := &Bundle{
		messages:    make(map[string]map[string]string),
		defaultLang: defaultLang,
	}
	_ = b.LoadFS(defaultLocalesFS)
	return b
}

// LoadFS loads and merges all .json files from the provided filesystem.
// e.g. "locales/ko.json" or "ko.json".
func (b *Bundle) LoadFS(f fs.FS) error {
	if f == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	return fs.WalkDir(f, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() {
			return err
		}
		if !strings.HasSuffix(path, ".json") {
			return nil
		}

		baseName := d.Name()
		lang := strings.TrimSuffix(baseName, ".json")

		data, err := fs.ReadFile(f, path)
		if err != nil {
			return err
		}

		var entries map[string]string
		if err := json.Unmarshal(data, &entries); err != nil {
			return err
		}

		if b.messages[lang] == nil {
			b.messages[lang] = make(map[string]string)
		}
		for k, v := range entries {
			b.messages[lang][k] = v
		}
		return nil
	})
}

// Get returns the translated string for the given lang and key.
// Falls back to defaultLang if not found in requested lang, then to fallback string or key itself.
func (b *Bundle) Get(lang, key, fallback string) string {
	b.mu.RLock()
	defer b.mu.RUnlock()

	if lang == "" {
		lang = b.defaultLang
	}

	// 1. Check requested language
	if msgMap, ok := b.messages[lang]; ok {
		if val, ok := msgMap[key]; ok {
			return val
		}
	}

	// 2. Check default language fallback
	if lang != b.defaultLang {
		if msgMap, ok := b.messages[b.defaultLang]; ok {
			if val, ok := msgMap[key]; ok {
				return val
			}
		}
	}

	// 3. Fallback string or key
	if fallback != "" {
		return fallback
	}
	return key
}

// DefaultLang returns the configured default language.
func (b *Bundle) DefaultLang() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.defaultLang
}
