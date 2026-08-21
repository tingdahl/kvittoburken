# Backend Architecture and Coding Guidelines

## 1. Domain vs. API Layer Separation
- **Domain Logic in Domain Packages**:
  - All business validation, domain rules, and data invariants (e.g., zero-sum balance, split count, date format validation) belong in the domain package (e.g., `server/transactions/`, `server/companies/`), NOT inside HTTP API handlers (`server/api/`).
  - Domain mutation methods (e.g., `AddTransactionRow`, `SetInitialBalance`) must validate their inputs and return domain errors (e.g., `*ValidationError`).
- **Thin API Handlers**:
  - API handlers in `server/api/` should only be responsible for:
    1. Authentication & authorization checks (`user.MayWriteCompany(...)`).
    2. Decoding request protobuf/payload.
    3. Invoking the appropriate domain client method.
    4. Mapping domain errors to HTTP responses (e.g., using `WriteDomainValidationError`).

## 2. Shared API Helpers & DRY Principles
- **Route Path Parameters**:
  - Standardize path parameters across all company routes (use `{compid}`).
  - Always use centralized helper functions in `server/api/commonapi.go` (`GetCompanyID`, `GetTransactionID`) rather than duplicating `r.PathValue` extraction and HTTP 400 error-writing boilerplate.

## 3. Client State & REST Endpoint Design
- The client downloads complete protobuf data snapshots (e.g., `transactions.pb`).
- Avoid creating individual `GET .../{id}` endpoints for sub-resources that the client already loads in full via the protobuf document snapshot.

## 4. Protobuf Evolution & Backwards Compatibility
- Always maintain existing field tag numbers when evolving protobuf schemas.
- Append new fields using subsequent field numbers (e.g., keeping `rows = 1` and adding `initial_balance = 2`).

## 5. Build & Execution Workflow
- Never run `cd` in shell commands; build frontend and protobuf assets from the repository root using `make build-assets` or the standard Makefile targets.
