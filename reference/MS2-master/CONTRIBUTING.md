# Contributing to MS2

Thank you for your interest in contributing to MS2! We welcome contributions from everyone.

## Getting Started

1.  **Fork the repository** on GitHub.
2.  **Clone** your fork locally.
3.  **Install Prerequisites**:
    *   Go 1.25+
    *   Docker & Docker Compose
    *   `buf` (for Protobuf generation)

## Development Workflow

1.  **Branching**: Create a new branch for your feature or fix (`git checkout -b feature/amazing-feature`).
2.  **Coding Standards**:
    *   Use `go fmt` to format your code.
    *   Follow standard Go conventions.
    *   Ensure all new services implement the Hybrid Interface pattern (`provider.go`).
3.  **Building**:
    *   Use the unified build script: `./build.ps1`.
    *   Ensure all binaries compile without errors.
4.  **Testing**:
    *   Run unit tests: `go test ./...`
    *   Verify locally using `docker-compose up`.

## Pull Request Process

1.  Push your branch to GitHub.
2.  Open a Pull Request against the `main` branch.
3.  Provide a clear description of the problem and solution.
4.  Ensure CI checks pass (if configured).

## License

By contributing, you agree that your contributions will be licensed under the MIT License.
