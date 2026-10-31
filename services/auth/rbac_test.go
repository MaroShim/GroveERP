package auth

import "testing"

func TestHasPermission(t *testing.T) {
	tests := []struct {
		role     string
		perm     string
		expected bool
	}{
		// Admin: wildcard access
		{RoleAdmin, PermProductRead, true},
		{RoleAdmin, PermOrderCancel, true},
		{RoleAdmin, PermFinanceJournalReverse, true},
		{RoleAdmin, "arbitrary.perm", true},

		// Operator: operational access
		{RoleOperator, PermProductRead, true},
		{RoleOperator, PermProductWrite, true},
		{RoleOperator, PermOrderCreate, true},
		{RoleOperator, PermOrderCancel, false}, // high-risk requires admin
		{RoleOperator, PermFinanceJournalReverse, false}, // high-risk requires admin
		{RoleOperator, PermFinanceReceipt, true},

		// Viewer: read-only access
		{RoleViewer, PermProductRead, true},
		{RoleViewer, PermProductWrite, false},
		{RoleViewer, PermOrderRead, true},
		{RoleViewer, PermOrderCreate, false},
		{RoleViewer, PermFinanceRead, true},
		{RoleViewer, PermFinanceWrite, false},

		// Unknown role
		{"guest", PermProductRead, false},
	}

	for _, tt := range tests {
		got := HasPermission(tt.role, tt.perm)
		if got != tt.expected {
			t.Errorf("HasPermission(%q, %q) = %v; want %v", tt.role, tt.perm, got, tt.expected)
		}
	}
}
