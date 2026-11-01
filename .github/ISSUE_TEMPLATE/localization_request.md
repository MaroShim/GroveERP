---
name: Fiscal Localization Request
about: Propose or contribute a country-specific tax, accounting, or payroll package (e.g. JP, UK, DE, VN)
title: '[L10N] Country Package: '
labels: 'localization, area/l10n'
assignees: ''
---

**Target Jurisdiction**
- Country Name: [e.g. Japan, Germany, Vietnam]
- ISO 3166-1 Alpha-2 Code: [e.g. JP, DE, VN]

**Regulatory Requirements**
1. **Tax Regime**:
   - [ ] Standard VAT / Sales Tax rate
   - [ ] Reduced / Exempt rates
   - [ ] Ledger tax account mapping
2. **Business Registration Identifier**:
   - Identifier name (e.g., Corporate Number, Steuernummer, MST)
   - Format and checksum algorithm
3. **Statutory Chart of Accounts**:
   - Standard national GAAP or statutory chart of accounts reference
4. **Payroll & Social Security Withholdings**:
   - Statutory health, pension, or unemployment insurance rates
   - Income tax withholding model

**Implementation Willingness**
- [ ] I am willing to submit a pull request implementing `internal/l10n/<country>/` following `internal/l10n/kr` and `internal/l10n/us`.
- [ ] I am providing domain reference information for the community to implement.

**References**
Official government tax authority links, regulatory documentation, or specifications.
