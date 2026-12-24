package billing

import (
	"testing"

	"grove/internal/db"
)

func FuzzValidateJournalEntry(f *testing.F) {
	f.Add(int64(10000), int64(10000), int64(0), int64(0))
	f.Add(int64(10000), int64(9999), int64(1), int64(0))
	f.Add(int64(-100), int64(-100), int64(0), int64(0))

	f.Fuzz(func(t *testing.T, dr1, cr1, dr2, cr2 int64) {
		entry := &db.JournalEntry{
			ID:          "je_fuzz",
			TotalAmount: dr1 + dr2,
		}
		lines := []*db.JournalLine{
			{ID: "jl_1", JournalEntryID: "je_fuzz", AccountCode: "1100", DebitAmount: dr1, CreditAmount: 0},
			{ID: "jl_2", JournalEntryID: "je_fuzz", AccountCode: "4100", DebitAmount: dr2, CreditAmount: cr1 + cr2},
		}
		err := db.ValidateJournalEntry(entry, lines)
		if err == nil {
			if dr1 < 0 || dr2 < 0 || cr1+cr2 < 0 {
				t.Fatal("ValidateJournalEntry accepted negative line amount")
			}
			if dr1+dr2 != cr1+cr2 {
				t.Fatal("ValidateJournalEntry accepted unbalanced journal")
			}
		}
	})
}
