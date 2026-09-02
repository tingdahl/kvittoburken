# AI Agent Guidelines

Welcome, future agents and AI assistants! When contributing to this codebase, please adhere to the following principles:

## 1. No Hardcoded "Magic Strings" or "Keys"
Do not pollute the code with hardcoded strings that act as keys, identifiers, or flags (e.g., `"gcp"`, `"scaleway"`, specific environment variable names, database role names, etc.). 
- **Always extract recurring strings into `const` or `var` definitions**.
- Define these constants inside the package they logically belong to (e.g., `gcp.ProviderName = "gcp"` inside the `publicclouds/gcp` package).
- Use these exported constants across the codebase instead of typing the raw string repeatedly.

## 2. Abstraction & Interfaces
- Try to rely on Go interfaces (like `StorageClient`) to wrap external logic.
- Cloud-specific code should remain isolated in its own package (e.g., `publicclouds/gcp`, `publicclouds/scaleway`) and expose an `Init()` method and any related Constants.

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

*Thank you for keeping the codebase clean, modular, and free of magic strings!*

