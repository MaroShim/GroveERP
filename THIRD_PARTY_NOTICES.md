# Third-Party Notices and Attributions

Grove is licensed under the **GNU General Public License v3.0 (GPL-3.0)** (see [`LICENSE`](LICENSE)).

This document acknowledges third-party open-source projects whose architectural patterns, domain concepts, localization structures, or code components have inspired or been adapted into Grove.

---

## 1. IOTA SDK (`iota-uz/iota-sdk`)

- **Repository**: https://github.com/iota-uz/iota-sdk
- **License**: Apache License 2.0
- **Usage & Attribution**:
  - Grove's domain module boundary conventions, ERP vertical domain concepts, localization key structures (`locales/*.json`), and select domain utilities draw inspiration from or adapt portions of `iota-uz/iota-sdk`, re-engineered natively for Grove's high-throughput stack (`Protobuf + Kitex + sqlc + htmx`).
  - In accordance with Section 4 of the Apache License, Version 2.0, any adapted files or localization resources retain attribution notices stating that they were modified for Grove.
- **License Text**: http://www.apache.org/licenses/LICENSE-2.0
