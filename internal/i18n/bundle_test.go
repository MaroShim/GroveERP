package i18n

import (
	"testing"
	"testing/fstest"
)

func TestBundle_DefaultAndFallback(t *testing.T) {
	b := NewBundle("ko")

	// 1. Check default Korean
	if title := b.Get("ko", "app.title", ""); title != "GROVE-ERP CLOUD-NATIVE HYBRID PLATFORM" {
		t.Errorf("expected Korean title, got %s", title)
	}
	if save := b.Get("ko", "common.save", ""); save != "저장" {
		t.Errorf("expected Korean '저장', got %s", save)
	}

	// 2. Check English
	if save := b.Get("en", "common.save", ""); save != "Save" {
		t.Errorf("expected English 'Save', got %s", save)
	}

	// 3. Fallback to defaultLang when not in requested lang
	if fallback := b.Get("en", "nonexistent.key", "DefaultFallback"); fallback != "DefaultFallback" {
		t.Errorf("expected fallback 'DefaultFallback', got %s", fallback)
	}

	// 4. Fallback to key when no fallback provided
	if keyVal := b.Get("en", "another.missing", ""); keyVal != "another.missing" {
		t.Errorf("expected key itself, got %s", keyVal)
	}
}

func TestBundle_LoadFS(t *testing.T) {
	b := NewBundle("ko")

	mockFS := fstest.MapFS{
		"locales/ja.json": &fstest.MapFile{
			Data: []byte(`{"common.save": "保存", "custom.item": "アイテム"}`),
		},
		"locales/ko.json": &fstest.MapFile{
			Data: []byte(`{"custom.item": "사용자정의 항목"}`),
		},
	}

	if err := b.LoadFS(mockFS); err != nil {
		t.Fatalf("LoadFS failed: %v", err)
	}

	if val := b.Get("ja", "common.save", ""); val != "保存" {
		t.Errorf("expected Japanese '保存', got %s", val)
	}

	if val := b.Get("ko", "custom.item", ""); val != "사용자정의 항목" {
		t.Errorf("expected merged Korean custom.item, got %s", val)
	}
}
