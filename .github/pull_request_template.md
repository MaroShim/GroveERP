## Description

A clear and concise summary of what this pull request introduces or fixes.

## Type of Change

- [ ] `feat`: New feature or domain module
- [ ] `fix`: Bug fix
- [ ] `docs`: Documentation updates
- [ ] `perf`: Performance improvement or latency reduction
- [ ] `refactor`: Code refactoring without functional changes
- [ ] `test`: New or modified tests

## 3-Stage Verification Checklist (Rule 16)

Before submitting, please ensure the following pass locally:

- [ ] **Stage 1 (Build)**: `go build -buildvcs=false -o bin/grove ./cmd/grove` compiles with 0 errors.
- [ ] **Stage 2 (Hermetic & Race Test)**:
  - `./bin/grove test --hermetic` passes in < 1ms (~600µs) with 100% balanced ledger.
  - `go test -v -race ./...` passes across all packages with 0 data races.
- [ ] **Stage 3 (Commit Policy)**: Commit adheres to Conventional Commits format with zero decorative emojis.

## Relevant Documents

- Specification / Plan: `doc/...` or `notes/...`
- Associated Issues: Fixes #
