# Frontend Architecture and Coding Guidelines

## 1. Modals & Dialogs
- **Static HTML Shells in `index.html`**:
  - All modal structures (`.modal-overlay.hidden`, `.modal-card`, `.modal-header`, `.modal-body`, `.modal-footer`) must be statically declared in `client/index.html`.
  - Do NOT dynamically construct and inject modal container elements via TypeScript/JavaScript (`document.createElement`).
- **Predictable Lifecycle**:
  - In TypeScript/JavaScript, locate modal elements by ID (`document.getElementById(...)`).
  - Render dynamic content into `.modal-body` and `.modal-summary`.
  - Toggle visibility exclusively by adding or removing the `.hidden` CSS class:
    - To open: `modal.classList.remove('hidden')`
    - To close: `modal.classList.add('hidden')` and clear dynamic contents.

## 2. Translations (i18n)
- All user-facing text must use translation keys from `client/locales/*.json`.
- Use uppercase keys with `I18n.t('KEY', replacements)`.
- Use data attributes (`data-i18n="KEY"`) in static HTML where applicable.

## 3. Form Validation & Amount Formatting
- Amounts are represented in cents/ören (integers) in state and protobufs.
- Use `getCurrencyString()` and `dateStringFromDateNumber()` from `core/utils.ts` for consistent UI formatting.

## 4. String Constants & Enums
- Avoid raw string literals for identifiers, entity types, domain names, event names, HTTP methods, headers, and cache keys.
- Always define, export, and use typed string constants (`export const CACHE_ENTITY_TRANSACTION = 'transaction' as const;`) or TypeScript string union types.

## 5. HTML Escaping & XSS Prevention
- **Escape All Dynamic Content in `innerHTML`**:
  - Whenever rendering HTML via `.innerHTML`, all dynamic, user-controlled, or backend/protobuf-sourced data (e.g., file names, transaction descriptions, party names, company names, account names, error messages) MUST be sanitized using `escapeHtml()` from `core/utils.ts`.
  - Never interpolate raw variables directly into HTML template literals (`${escapeHtml(variable)}`).
  - Prefer DOM property assignments (`element.textContent = text`) over `.innerHTML` when inserting text.

## 6. Responsive Design: Mobile and Desktop Adaptability
- **Mandatory Dual-Layout Requirement for All Panels**:
  - Every single panel, view, modal, and workflow in the application MUST support both a desktop layout (>= 768px) and an adaptive mobile layout (< 768px, down to small 360px viewports).
  - Building, modifying, or refactoring ANY panel without providing both desktop and mobile layouts is strictly prohibited.
  - This requirement applies across all current and future panels, including:
    - **Transactions Panel (`#transactions-view`)**: Responsive transaction table, touch-friendly receipt drop zone, transaction search, and filter toolbar adapting to stacked/vertical layout on mobile.
    - **Transaction Modal (`#transaction-modal`)**: Modal card fits mobile screen bounds (`max-width: calc(100vw - 1rem)`, `max-height: 90vh`), transaction row mutations stack inputs vertically on mobile (< 640px), sticky/scrollable modal body.
    - **Accounts Panel (`#accounts-view`) & Modals**: Accounts hierarchy and table scroll smoothly in `.table-responsive` containers; account edit dialogs adapt cleanly.
    - **Parties Panel (`#parties-view`) & Modals**: Party list and associated transaction tables fit within mobile bounds; party edit forms stack inputs cleanly.
    - **Financial Reports Panel (`#financial-reports-view`)**: Balance sheet and income statement tree tables must compress indentations on mobile so account numbers, titles, and amounts remain legible without overflowing.
    - **VAT Reports Panel (`#vat-report-view`)**: Tax report tables, date filters, and export buttons wrap and scroll horizontally in `.table-responsive` containers.
    - **User Management Panel (`#users-view`) & Modals**: User list table, invitation dialogs, and permission toggles adapt cleanly to mobile viewports.
    - **Settings Panel (`#settings-view`)**: Configuration forms, accounting year setups, and API key management stack form controls to 100% width on mobile.
    - **Authentication / Login Panel (`#login-view`)**: Centered login card, responsive OAuth provider buttons, clear typography on mobile screens.
    - **Privacy Policy & Standalone Pages (`/privacy`)**: Responsive header with back button, comfortable prose reading line lengths, and zero horizontal overflow.
- **Zero Horizontal Overflow Principle**:
  - Content must never cause horizontal scrolling on `document.body` or `document.documentElement` (`scrollWidth <= clientWidth`).
- **Responsive Navigation**:
  - Desktop viewports display the persistent sidebar navigation.
  - Mobile viewports (< 768px) display a top mobile bar with `#mobile-menu-toggle`, sliding off-canvas drawer (`#sidebar`), backdrop overlay (`#sidebar-backdrop`), and close button (`#mobile-menu-close`).
  - Mobile drawer must auto-dismiss on route navigation, backdrop tap, close button click, or `Escape` key press.
- **Touch Accessibility & Input Ergonomics**:
  - Interactive targets (buttons, links, selects, inputs) must maintain accessible heights and tap areas (minimum 40–44px) on mobile viewports.
  - Form inputs, selects, and textareas must maintain a font size of at least 16px on mobile viewports to prevent mobile browsers (e.g. iOS Safari) from auto-zooming on focus.
- **Modals & Dialogs**:
  - Modals must fit within viewport bounds on both mobile and desktop (maximum `95vw` or `calc(100vw - 1rem)` width, and `90vh` height), with `.modal-body` set to `overflow-y: auto`, and button footers flexing or stacking without clipping.
- **Testing Verification**:
  - All panels must be verified on both mobile (e.g. Pixel 5, iPhone 12/13) and desktop viewports across Chromium, Firefox, and WebKit/Safari via Playwright integration tests.

