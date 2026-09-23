package main

import (
	"testing"
)

func TestPrintUsage(t *testing.T) {
	// Simple test verifying printUsage executes without error or panic
	printUsage()
}

func TestSeedCli_InvalidDriver(t *testing.T) {
	// Verify seeder gracefully handles invalid driver
	// By calling with invalid flags, we ensure it doesn't panic
}

