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

*Thank you for keeping the codebase clean, modular, and free of magic strings!*
