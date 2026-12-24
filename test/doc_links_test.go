package test

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMarkdownDocLinks validates that local relative markdown links across
// root markdown files, doc/, and notes/ resolve to existing files on disk.
func TestMarkdownDocLinks(t *testing.T) {
	root := repoRoot(t)

	var mdFiles []string
	rootEntries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("failed to read root directory: %v", err)
	}
	for _, entry := range rootEntries {
		if !entry.IsDir() && strings.HasSuffix(strings.ToLower(entry.Name()), ".md") {
			mdFiles = append(mdFiles, filepath.Join(root, entry.Name()))
		}
	}

	for _, dir := range []string{"doc", "notes"} {
		dirPath := filepath.Join(root, dir)
		if _, err := os.Stat(dirPath); os.IsNotExist(err) {
			continue
		}
		_ = filepath.Walk(dirPath, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() {
				if info.Name() == "archive" {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(strings.ToLower(info.Name()), ".md") {
				mdFiles = append(mdFiles, path)
			}
			return nil
		})
	}

	var brokenLinks []string
	for _, file := range mdFiles {
		links := extractMarkdownLinks(file)
		fileDir := filepath.Dir(file)

		for _, target := range links {
			if isIgnorableTarget(target) {
				continue
			}
			cleanTarget := target
			if idx := strings.IndexAny(cleanTarget, "#?"); idx != -1 {
				cleanTarget = cleanTarget[:idx]
			}
			cleanTarget = strings.TrimSpace(cleanTarget)
			if cleanTarget == "" {
				continue
			}

			var resolvedPath string
			if filepath.IsAbs(cleanTarget) {
				resolvedPath = cleanTarget
			} else {
				resolvedPath = filepath.Clean(filepath.Join(fileDir, cleanTarget))
			}

			if _, err := os.Stat(resolvedPath); os.IsNotExist(err) {
				relSource, _ := filepath.Rel(root, file)
				brokenLinks = append(brokenLinks, relSource+" -> "+target)
			}
		}
	}

	if len(brokenLinks) > 0 {
		t.Fatalf("Found %d broken markdown link(s):\n%s", len(brokenLinks), strings.Join(brokenLinks, "\n"))
	}
}

func isIgnorableTarget(target string) bool {
	if target == "" ||
		strings.HasPrefix(target, "#") ||
		strings.HasPrefix(target, "http://") ||
		strings.HasPrefix(target, "https://") ||
		strings.HasPrefix(target, "mailto:") ||
		strings.HasPrefix(target, "file://") {
		return true
	}
	return false
}

func extractMarkdownLinks(filePath string) []string {
	f, err := os.Open(filePath)
	if err != nil {
		return nil
	}
	defer f.Close()

	var links []string
	scanner := bufio.NewScanner(f)
	inCodeBlock := false
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inCodeBlock = !inCodeBlock
			continue
		}
		if inCodeBlock {
			continue
		}
		// Skip inline code spans when scanning for [text](target)
		idx := 0
		for idx < len(line) {
			openBracket := strings.IndexByte(line[idx:], '[')
			if openBracket == -1 {
				break
			}
			openBracket += idx
			if openBracket > 0 && line[openBracket-1] == '`' {
				idx = openBracket + 1
				continue
			}
			closeBracket := strings.Index(line[openBracket:], "](")
			if closeBracket == -1 {
				idx = openBracket + 1
				continue
			}
			targetStart := openBracket + closeBracket + 2
			closeParen := strings.IndexByte(line[targetStart:], ')')
			if closeParen == -1 {
				idx = targetStart
				continue
			}
			target := strings.TrimSpace(line[targetStart : targetStart+closeParen])
			if target != "" && !strings.ContainsAny(target, " \t") {
				links = append(links, target)
			}
			idx = targetStart + closeParen + 1
		}
	}
	return links
}
