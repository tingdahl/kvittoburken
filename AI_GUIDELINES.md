# AI Agent Guidelines

Welcome, future agents and AI assistants! When contributing to this codebase, please adhere to the following principles:

## 1. No Hardcoded "Magic Strings" or "Keys"
Do not pollute the code with hardcoded strings that act as keys, identifiers, or flags (e.g., `"gcp"`, `"s3"`, specific environment variable names, database role names, etc.). 
- **Always extract recurring strings into `const` or `var` definitions**.
- Define these constants inside the package they logically belong to (e.g., `gcp.ProviderName = "gcp"` inside the `publicclouds/gcp` package).
- Use these exported constants across the codebase instead of typing the raw string repeatedly.

## 2. Abstraction & Interfaces
- Try to rely on Go interfaces (like `StorageClient`) to wrap external logic.
- Cloud-specific code should remain isolated in its own package (e.g., `publicclouds/gcp`, `publicclouds/provider_s3.go`) and expose an `Init()` method and any related Constants.

## 3. Environment Variables
- Ensure all environment variables used by the application are properly documented in `.env-template`.
- Read them centrally or in the specific cloud `Init()` packages, avoiding `os.Getenv` scattered deeply within business logic.

## 4. Translations
- Ensure all user visible text is extracted to a translation file (we use json files under client/locales).
- The key for the translation is the text in uppercase.
- Use I18n.t('KEY') to get the translation.

## 5. File rename / move
- Use git to rename or move files to preserve history

## 6. Modals & Dialogs
- All modal dialogs must have their shell defined statically in `client/index.html`.
- Do not dynamically create modal containers via JavaScript; query them by ID and toggle visibility using the `.hidden` class.

## 7. HTML Escaping & XSS Prevention
- **Always escape dynamic values inserted into HTML**:
  - Whenever using `.innerHTML` or generating HTML templates in the frontend, all user-controlled, external, or backend-sourced fields (file names, transaction descriptions, entity names, error messages, etc.) MUST be sanitized using `escapeHtml()` from `core/utils.ts`.
  - Prefer `element.textContent` over `innerHTML` when setting text content.

## 8. Mobile & Desktop Responsive Design Requirement
- **Both mobile (< 768px down to 360px) and desktop (>= 768px) layouts are an absolute requirement for all panels**:
  - Every panel (transactions, accounts, parties, financial reports, VAT reports, users, settings, login, modals) must explicitly provide and support both desktop and mobile layouts.
  - Never allow content to cause horizontal overflow on `document.body` (`scrollWidth <= clientWidth`).
  - Wrap multi-column tables in `.table-responsive` scrolling containers.
  - Form inputs, selects, buttons, and dialogs must maintain accessible tap targets (min 40–44px) and prevent mobile zoom-on-focus (min 16px font size on mobile).
  - Navigation must provide an off-canvas drawer / mobile menu toggle on mobile screens.
  - Integration tests must verify responsiveness across desktop and mobile browsers.

*Thank you for keeping the codebase clean, modular, and free of magic strings!*


