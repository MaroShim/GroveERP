package id

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrInvalidDocPrefix = errors.New("id: document prefix must be non-empty")
	ErrInvalidDocPeriod = errors.New("id: document period must be 6-digit YYYYMM")
	ErrInvalidDocSeq    = errors.New("id: document sequence must be positive")
)

// Standard human-readable business document number prefixes (separate from ULID PKs).
const (
	DocPrefixOrder     = "ORD"
	DocPrefixPO        = "PO"
	DocPrefixGRN       = "GRN"
	DocPrefixInvoice   = "INV"
	DocPrefixJournal   = "JE"
	DocPrefixRMA       = "RMA"
	DocPrefixWorkOrder = "WO"
)

// FormatDocNo formats a human-readable document number (e.g., ORD-202612-0001)
// while keeping database primary keys as monotonic ULIDs.
func FormatDocNo(prefix, periodYYYYMM string, seq int64) (string, error) {
	p := strings.ToUpper(strings.TrimSpace(prefix))
	if p == "" {
		return "", ErrInvalidDocPrefix
	}
	if len(periodYYYYMM) != 6 {
		return "", ErrInvalidDocPeriod
	}
	for i := 0; i < 6; i++ {
		if periodYYYYMM[i] < '0' || periodYYYYMM[i] > '9' {
			return "", ErrInvalidDocPeriod
		}
	}
	if seq <= 0 {
		return "", ErrInvalidDocSeq
	}
	return fmt.Sprintf("%s-%s-%04d", p, periodYYYYMM, seq), nil
}

// FormatDocNoAt formats a human-readable document number using the UTC YYYYMM of t.
func FormatDocNoAt(prefix string, t time.Time, seq int64) (string, error) {
	return FormatDocNo(prefix, t.UTC().Format("200601"), seq)
}
