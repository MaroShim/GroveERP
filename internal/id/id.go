package id

import (
	"crypto/rand"
	"io"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"
)

var (
	defaultEntropy   io.Reader
	defaultEntropyMu sync.Mutex
)

func init() {
	defaultEntropy = ulid.Monotonic(rand.Reader, 0)
}

// New generates a new 26-character Crockford Base32 ULID.
func New() string {
	defaultEntropyMu.Lock()
	defer defaultEntropyMu.Unlock()

	return ulid.MustNew(ulid.Timestamp(time.Now()), defaultEntropy).String()
}

// NewWithPrefix generates a sortable ULID with a domain prefix (e.g. "ord_01ARZ3NDEKTSV4RRFFQ69G5FAV").
func NewWithPrefix(prefix string) string {
	return prefix + New()
}

// IsValid checks whether a string is a valid 26-char ULID (or prefixed ULID).
func IsValid(s string) bool {
	if len(s) == 26 {
		_, err := ulid.Parse(s)
		return err == nil
	}
	if len(s) > 26 {
		last26 := s[len(s)-26:]
		_, err := ulid.Parse(last26)
		return err == nil
	}
	return false
}

// Time extracts the timestamp embedded within a ULID string.
func Time(s string) (time.Time, error) {
	if len(s) > 26 {
		s = s[len(s)-26:]
	}
	u, err := ulid.Parse(s)
	if err != nil {
		return time.Time{}, err
	}
	return ulid.Time(u.Time()), nil
}
