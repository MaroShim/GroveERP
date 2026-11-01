# Security Policy

## Supported Versions

We actively provide security updates and bug fixes for the following versions of GroveERP:

| Version | Supported          |
| ------- | ------------------ |
| 1.0.x   | :white_check_mark: |
| < 1.0   | :x:                |

---

## Reporting a Vulnerability

The GroveERP security team takes all vulnerabilities seriously. We appreciate your efforts to responsibly disclose your findings.

### Responsible Disclosure Process

1. **Do NOT report security vulnerabilities via public GitHub issues, discussions, or pull requests.**
2. Please report vulnerabilities directly via **GitHub Private Vulnerability Reporting** on this repository:
   - Navigate to **Security** > **Advisories** > **Report a vulnerability**.
   - Or email the maintainers directly at: `security@groveerp.com`
3. Include the following details in your report:
   - Type of vulnerability (e.g., authentication bypass, injection, data leak)
   - Step-by-step instructions or proof-of-concept (PoC) to reproduce the issue
   - Affected components, endpoints, or CLI commands
   - Any suggested mitigations or patches

### Response Timeline

- **Initial Response**: Within 48 hours of receipt.
- **Triage & Assessment**: Within 5 business days.
- **Fix & Public Advisory**: Coordinated release with reporter attribution.

---

## Architecture & Defense-in-Depth

For details on GroveERP's core security invariants (PocketBase isolated IdP, shell injection immunity, defense-in-depth, and container hardening), please review the complete [Security Architecture Specification](doc/SECURITY.md).
