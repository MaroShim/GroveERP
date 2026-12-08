package id

import (
	"errors"
	"testing"
	"time"
)

func TestFormatDocNo(t *testing.T) {
	got, err := FormatDocNo(DocPrefixOrder, "202612", 1)
	if err != nil || got != "ORD-202612-0001" {
		t.Fatalf("expected ORD-202612-0001, got %q (err=%v)", got, err)
	}

	got, err = FormatDocNo(" je ", "202612", 12345)
	if err != nil || got != "JE-202612-12345" {
		t.Fatalf("expected JE-202612-12345, got %q (err=%v)", got, err)
	}

	ts := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
	got, err = FormatDocNoAt(DocPrefixPO, ts, 42)
	if err != nil || got != "PO-202601-0042" {
		t.Fatalf("expected PO-202601-0042, got %q (err=%v)", got, err)
	}

	if _, err := FormatDocNo("", "202612", 1); !errors.Is(err, ErrInvalidDocPrefix) {
		t.Fatalf("expected ErrInvalidDocPrefix, got %v", err)
	}
	for _, badPeriod := range []string{"", "2026-12", "20261a"} {
		if _, err := FormatDocNo(DocPrefixOrder, badPeriod, 1); !errors.Is(err, ErrInvalidDocPeriod) {
			t.Fatalf("expected ErrInvalidDocPeriod for %q, got %v", badPeriod, err)
		}
	}
	for _, badSeq := range []int64{0, -5} {
		if _, err := FormatDocNo(DocPrefixOrder, "202612", badSeq); !errors.Is(err, ErrInvalidDocSeq) {
			t.Fatalf("expected ErrInvalidDocSeq for %d, got %v", badSeq, err)
		}
	}
}
