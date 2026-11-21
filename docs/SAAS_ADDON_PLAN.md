# Open-Source Core + Commercial SaaS Addon — Implementation Plan

This document specifies how to prepare `kvittoburken.se` so it can be published as an open-source core while a separate private SaaS repository (`kvittoburken-saas`) layers commercial billing, entitlements, and subscription UI on top as a clean addon — with zero code duplication and full type safety.

---

## Architecture Overview

```
┌──────────────────────────────────────────────────────────────────────┐
│ Public OSS Repo: kvittoburken.se                                     │
│                                                                      │
│  Backend (Go)                                                        │
│   ├── server/app/           Importable server wiring & app.Run(opts) │
│   ├── server/api/           AccessChecker interface (AllowAll default)│
│   └── server/main.go        5-line OSS entrypoint                    │
│                                                                      │
│  Frontend (TypeScript + esbuild)                                     │
│   ├── client/src/core/extension.ts       Typed AppExtension contract │
│   ├── client/src/core/extension_noop.ts  Default OSS no-op addon     │
│   ├── client/build.js                    @app-extension esbuild swap │
│   └── client/index.html                  Empty placeholder slots     │
└──────────────────────────────────────────────────────────────────────┘
                                 ▲
                                 │ imports server/app (Go module)
                                 │ builds client with EXTENSION_ENTRY=...
┌────────────────────────────────┴─────────────────────────────────────┐
│ Private SaaS Repo: kvittoburken-saas                                 │
│                                                                      │
│  ├── server/main.go         Wires goutils/entitlement + billing      │
│  ├── server/billing/        Stripe checkout, webhooks, status API    │
│  └── client/extension.ts    Implements AppExtension (badge, CTA, RO) │
└──────────────────────────────────────────────────────────────────────┘
```

### Core Principles
1. **Zero SaaS clutter in OSS:** Self-hosters get the full app with no billing UI, no Stripe dependencies, and no extra S3 entitlement reads (`AllowAllAccessChecker` + `extension_noop.ts`).
2. **Airtight backend enforcement:** Read-only mode is enforced centrally on the backend in `server/api/` (returning `402 Payment Required`), not just hidden in the UI.
3. **Build-time frontend swap (not runtime `extension.js`):** Swapping `@app-extension` via esbuild preserves TypeScript compile-time checks, automatic SRI hashing, CSP compliance, and Zstd pre-compression via `scripts/version_assets.go`.

---

## Phase 1: Backend Extension Points (in `kvittoburken.se`)

### 1.1 Add `AccessChecker` Interface & Default Implementation
Create `server/api/access.go`:

```go
package api

import (
	"context"
	"bokforing/users"
)

// AccessChecker allows commercial/hosted deployments to enforce subscription
// or entitlement policies (e.g., read-only mode when a subscription expires)
// on top of standard user role checks.
type AccessChecker interface {
	// CanWriteCompany reports whether mutations are allowed for companyID.
	// Returning (false, nil) triggers HTTP 402 Payment Required.
	CanWriteCompany(ctx context.Context, user *users.User, companyID int64) (bool, error)

	// CanCreateCompany reports whether the user is allowed to create or import a new company.
	CanCreateCompany(ctx context.Context, user *users.User) (bool, error)
}

// AllowAllAccessChecker is the default OSS implementation: all role-authorized
// actions are permitted with zero external lookups.
type AllowAllAccessChecker struct{}

func (AllowAllAccessChecker) CanWriteCompany(context.Context, *users.User, int64) (bool, error) {
	return true, nil
}

func (AllowAllAccessChecker) CanCreateCompany(context.Context, *users.User) (bool, error) {
	return true, nil
}
```

Provide a package-level setter (or inject via handler struct):
- `SetAccessChecker(checker AccessChecker)` (defaults to `AllowAllAccessChecker{}`).
- Add a helper `checkCompanyWriteAccess(w http.ResponseWriter, r *http.Request, user *users.User, companyID int64) bool` that calls `accessChecker.CanWriteCompany(r.Context(), user, companyID)`:
  - On `err != nil`: log error and return `500 Internal Server Error`.
  - On `!allowed`: write `402 Payment Required` with protobuf `common.ApiError{ErrorKey: "ERROR_SUBSCRIPTION_REQUIRED", Error: "Active subscription required"}` (matching `WriteValidationError` style).

### 1.2 Wire `AccessChecker` into All Write Endpoints
1. **`server/api/commonapi.go` — `hasCompanyWritePermission(w, r)`**:
   - After `user.MayWriteCompany(compIDInt)` passes, call `checkCompanyWriteAccess(w, r, user, compIDInt)`.
   - This automatically protects all 16 write endpoints across:
     - `server/api/accountingapi.go` (6 write endpoints)
     - `server/api/bankingapi.go` (7 write endpoints)
     - `server/api/filesapi.go` (3 write endpoints)
2. **`server/api/companiesapi.go`**:
   - `handleUpdateCompany` (~line 209, after `user.MayWriteCompany(id)`): check `CanWriteCompany`.
   - `handleUndeleteCompany` (~line 309, after role check): check `CanWriteCompany`.
   - `handleDeleteCompany` (~line 250+, verify exact line): decide whether deleting a company is allowed in read-only mode (typically **allow** GDPR/account deletion even when expired, or gate explicitly — document the choice clearly).
   - `handleExportCompany` (~line 473): keep **allowed** in read-only mode so users can always export their own data.
   - `handleCreateCompany` & `handleImportCompany` (via `executeCompanyCreation`): check `CanCreateCompany(ctx, user)`.

### 1.3 Extract Importable `server/app` Package
Currently `server/main.go`, `server/html.go`, `server/static.go`, `server/static_stub.go`, `server/storage_s3.go`, and `server/storage_gcp.go` are all `package main`, which prevents another Go module from importing them.

1. Create `server/app/` package containing:
   - `options.go`:
     ```go
     type Options struct {
         AccessChecker      api.AccessChecker
         RegisterRoutes     func(mux *http.ServeMux, authMW func(http.Handler) http.Handler, auditLogger *slog.Logger)
         OnStartup          func(ctx context.Context) error
         ExtraCSPConnectSrc []string
     }

     func DefaultOptions() Options {
         return Options{
             AccessChecker: api.AllowAllAccessChecker{},
         }
     }
     ```
   - `app.go`: Move `Run(opts Options)`, `assertRequiredEnv()`, `loadOIDCConfigJSON()`, and storage fallback registration from `server/main.go`.
   - `routes.go` (moved via `git mv` from `server/html.go` and `server/html_test.go`):
     - Call `api.SetAccessChecker(opts.AccessChecker)`.
     - Call `opts.RegisterRoutes(mainMux, jwtAuth, auditLogger)` if non-nil (so the SaaS addon can mount `/api/v1/billing/*` and public webhooks).
   - `static.go`, `static_stub.go`, `static_test.go` (moved via `git mv` from `server/`):
     - Append `opts.ExtraCSPConnectSrc` to `connect-src` in `buildCSP(...)` if provided.
2. Keep `server/main.go` as a thin OSS entrypoint:
   ```go
   package main

   import "bokforing/app"

   func main() {
       app.Run(app.DefaultOptions())
   }
   ```
   *(Keep `server/storage_s3.go` and `server/storage_gcp.go` registering drivers into `app` / `goutils/storage` via build tags as today.)*
3. **Module path (when ready to publish):**
   - Consider updating `server/go.mod` from `module bokforing` to `module github.com/tingdahl/kvittoburken.se/server` (updating internal imports accordingly) so external repos can `go get` it cleanly without a `replace` directive. This can be done as a dedicated mechanical commit.

### 1.4 Backend Unit Tests
- Add tests in `server/api/access_test.go` (or `companiesapi_test.go` + `accountingapi_test.go`):
  - With a mock `AccessChecker` returning `CanWriteCompany = false`:
    - `POST`/`PUT`/`DELETE` on accounting, banking, files, and company update return `402 Payment Required` with `ERROR_SUBSCRIPTION_REQUIRED`.
    - `GET` endpoints and `GET /api/v1/companies/{compid}/export` still return `200 OK`.
  - With a mock `AccessChecker` returning `CanCreateCompany = false`:
    - `POST /api/v1/companies` returns `402 Payment Required`.
  - Verify `AllowAllAccessChecker` preserves all existing test behavior.

---

## Phase 2: Frontend Extension Contract & Placeholders (in `kvittoburken.se`)

### 2.1 Define `AppExtension` Contract & No-Op Default
1. Create `client/src/core/extension.ts`:
   ```ts
   import type { AuthManager } from './auth.js';
   import type { CompanyManager } from '../features/company/company_manager.js';
   import type { PageManager } from '@tingdahl/tsutils/ui';

   export interface ExtensionContext {
       authManager: AuthManager;
       companyManager: CompanyManager;
       pageManager: PageManager;
       getToken: () => Promise<string | null>;
       notifyReadOnlyChanged: () => void;
   }

   export interface AppExtension {
       init(ctx: ExtensionContext): Promise<void>;
       onCompanyChanged(companyId: string | null): Promise<void>;
       isReadOnly(companyId: string | null): boolean;
       renderHeaderSlot(container: HTMLElement): void;
       renderBannerSlot(container: HTMLElement): void;
       renderCompanySettingsSlot(container: HTMLElement, companyId: string): void;
   }
   ```
2. Create `client/src/core/extension_noop.ts`:
   ```ts
   import type { AppExtension } from './extension.js';

   export const appExtension: AppExtension = {
       async init() {},
       async onCompanyChanged() {},
       isReadOnly() {
           return false;
       },
       renderHeaderSlot() {},
       renderBannerSlot() {},
       renderCompanySettingsSlot() {},
   };
   ```

### 2.2 Configure Build-Time Swap in `client/build.js`, `tsconfig.json`, and `Makefile`
1. **`client/tsconfig.json`**: Add path alias so `tsc --noEmit` resolves `@app-extension` to the OSS no-op implementation by default:
   ```json
   "paths": {
     "@app-extension": ["./src/core/extension_noop.ts"]
   }
   ```
2. **`client/build.js`**: Add a small esbuild plugin:
   ```js
   const extensionEntry = process.env.EXTENSION_ENTRY
       ? path.resolve(process.env.EXTENSION_ENTRY)
       : path.resolve('src/core/extension_noop.ts');

   const extensionPlugin = {
       name: 'app-extension',
       setup(build) {
           build.onResolve({ filter: /^@app-extension$/ }, () => ({
               path: extensionEntry,
           }));
       },
   };
   ```
   Include `extensionPlugin` in `plugins: [noInquirePlugin, extensionPlugin]`.
3. **`client/vitest.config.ts`** (or `vite.config.ts`): Alias `@app-extension` to `src/core/extension_noop.ts` so Vitest resolves it cleanly and tests can mock it with `vi.mock('@app-extension', ...)`.
4. **`Makefile`**: Pass `EXTENSION_ENTRY="$(EXTENSION_ENTRY)"` through `build-assets`:
   ```makefile
   cd client && ASSETS_URL="$(ASSETS_URL)" API_BASE_URL="$(API_BASE_URL)" EXTENSION_ENTRY="$(EXTENSION_ENTRY)" npm run build
   ```

### 2.3 Add Empty Placeholder Slots in HTML & CSS
1. **`client/index.html`**:
   - Inside `<div class="header-metadata-group">`:
     ```html
     <div id="header-extension-slot" class="extension-slot"></div>
     ```
   - At the top of `<main class="main-content" id="main-content">` (above `#loading-state`):
     ```html
     <div id="banner-extension-slot" class="extension-slot"></div>
     ```
   - Inside the company settings panel (`#company-settings-panel` or rendered in `company_settings_page.ts`):
     ```html
     <div id="company-settings-extension-slot" class="extension-slot"></div>
     ```
2. **`client/assets/kvittoburken.css`**:
   - Hide unused slots automatically in OSS mode:
     ```css
     .extension-slot:empty {
         display: none;
     }
     ```
   - Add read-only utility styles (e.g. `body.read-only .write-only-action { display: none; }` or disabled styling) — ensure both desktop (`>= 768px`) and mobile (`< 768px` down to `360px`) layouts remain clean when the header badge or banner slot is populated.

### 2.4 Wire `appExtension` & Native Read-Only Mode in OSS Frontend
1. **`client/src/index.ts`**:
   - Import `{ appExtension } from '@app-extension'`.
   - Call `await appExtension.init({ authManager, companyManager, pageManager, getToken, notifyReadOnlyChanged })` after `authManager.establishSession()` succeeds.
   - In `companySelectionChanged(companyId, ...)`:
     - Call `await appExtension.onCompanyChanged(companyId)`.
     - Call `applyReadOnlyState(companyId)` which toggles `document.body.classList.toggle('read-only', appExtension.isReadOnly(companyId))` and invokes `renderHeaderSlot` / `renderBannerSlot` on their respective containers.
2. **Read-only UI behavior across OSS pages**:
   - Audit mutation triggers (create/edit/delete transactions, upload/delete files, import bank statements, edit accounts/settings) and tag or disable them when `appExtension.isReadOnly(companyId)` is `true` (or via a shared `isReadOnly` CSS class + click/submit guard).
   - Add a Swedish/English translation key for `ERROR_SUBSCRIPTION_REQUIRED` in `client/locales/sv.json` so any `402` API response renders a clear message.
3. **Frontend Unit Tests**:
   - Add a Vitest test verifying:
     - Default `@app-extension` returns `isReadOnly() === false` and leaves placeholder slots empty.
     - With a mocked `AppExtension` returning `isReadOnly() === true`, `body.read-only` is applied and placeholder render hooks are invoked with the expected DOM containers.

---

## Phase 3: Private SaaS Repo (`kvittoburken-saas`) Blueprint

Once Phases 1 and 2 are complete in `kvittoburken.se`, the private repo only needs:

```
kvittoburken-saas/
├── go.mod                  # requires kvittoburken.se/server + goutils
├── server/
│   ├── main.go             # calls app.Run(app.Options{AccessChecker: ..., RegisterRoutes: ...})
│   └── billing/
│       ├── checker.go      # implements api.AccessChecker via goutils/entitlement
│       └── handlers.go     # /api/v1/billing/status, /checkout, /portal, Stripe webhook
├── client/
│   └── extension.ts        # implements AppExtension (paid-until badge, Subscribe CTA, read-only banner)
├── Makefile                # builds kvittoburken.se frontend with EXTENSION_ENTRY=.../client/extension.ts
└── Dockerfile              # builds Go binary from kvittoburken-saas + frontend assets
```

---

## Verification Checklist (for Implementing Agent)

After completing Phases 1 and 2 in `kvittoburken.se`:
1. `make` succeeds with no `EXTENSION_ENTRY` set (OSS default build).
2. `make lint` (`go vet ./...` and `npx tsc --noEmit`) passes cleanly.
3. `make test` passes all Go and Vitest tests (including new `AccessChecker` `402` tests and mock `AppExtension` read-only tests).
4. Visually verify (desktop `>= 768px` and mobile `360px`) that OSS mode renders identically with empty `.extension-slot` elements hidden, and that read-only mode cleanly displays the header badge/banner and disables write actions.
5. Do **not** run `git add` / `git commit` unless explicitly instructed; use `git mv` for any moved files.
