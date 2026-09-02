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
