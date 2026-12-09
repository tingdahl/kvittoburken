import { HTTP_EVENT_CLICK, STORAGE_THEME_PREFERENCE } from './common.js';
import { I18n } from './i18n.js';

export type AppTheme = 'light' | 'dark';

type ThemeChangeListener = (theme: AppTheme) => void;
const listeners: ThemeChangeListener[] = [];

/**
 * Returns the effective theme based on OS `prefers-color-scheme`.
 * Defaults to 'light'.
 */
export function getSystemPreferredTheme(): AppTheme {
    if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
        if (window.matchMedia('(prefers-color-scheme: dark)').matches) {
            return 'dark';
        }
    }
    return 'light';
}

/**
 * Returns the saved user theme override from localStorage, or falls back to OS preference.
 */
export function getCurrentTheme(): AppTheme {
    try {
        const saved = localStorage.getItem(STORAGE_THEME_PREFERENCE);
        if (saved === 'light' || saved === 'dark') {
            return saved;
        }
    } catch {
        // Ignore restricted storage / private browsing
    }
    return getSystemPreferredTheme();
}

/**
 * Applies the given theme to documentElement, body, and meta[name="color-scheme"].
 */
export function applyTheme(theme: AppTheme): void {
    document.documentElement.setAttribute('data-theme', theme);
    if (document.body) {
        document.body.setAttribute('data-theme', theme);
    }

    let metaTheme = document.querySelector('meta[name="color-scheme"]') as HTMLMetaElement | null;
    if (!metaTheme) {
        metaTheme = document.createElement('meta');
        metaTheme.name = 'color-scheme';
        if (document.head && typeof document.head.appendChild === 'function') {
            document.head.appendChild(metaTheme);
        }
    }
    metaTheme.content = theme;

    listeners.forEach((cb) => cb(theme));
}

/**
 * Persists and applies the given theme preference.
 */
export function setTheme(theme: AppTheme): void {
    try {
        localStorage.setItem(STORAGE_THEME_PREFERENCE, theme);
    } catch {
        // Ignore restricted storage / private browsing
    }
    applyTheme(theme);
}

/**
 * Toggles between 'light' and 'dark', persisting the new preference.
 */
export function toggleTheme(): AppTheme {
    const next: AppTheme = getCurrentTheme() === 'dark' ? 'light' : 'dark';
    setTheme(next);
    return next;
}

/**
 * Registers a listener for theme changes and returns an unsubscribe cleanup function.
 */
export function onThemeChange(cb: ThemeChangeListener): () => void {
    listeners.push(cb);
    return () => {
        const idx = listeners.indexOf(cb);
        if (idx !== -1) listeners.splice(idx, 1);
    };
}

/**
 * Initializes the theme system on startup and tracks OS theme changes when no manual override is saved.
 */
export function initTheme(): AppTheme {
    const initial = getCurrentTheme();
    applyTheme(initial);

    if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
        const mediaQuery = window.matchMedia('(prefers-color-scheme: dark)');
        const handleSystemChange = (e: MediaQueryListEvent) => {
            let manualOverride: string | null = null;
            try {
                manualOverride = localStorage.getItem(STORAGE_THEME_PREFERENCE);
            } catch {
                // Ignore restricted storage / private browsing
            }
            if (!manualOverride) {
                applyTheme(e.matches ? 'dark' : 'light');
            }
        };

        if (typeof mediaQuery.addEventListener === 'function') {
            mediaQuery.addEventListener('change', handleSystemChange);
        } else if (typeof (mediaQuery as any).addListener === 'function') {
            (mediaQuery as any).addListener(handleSystemChange);
        }
    }

    return initial;
}

/**
 * Updates a theme toggle button's icon, label, title, and aria-label.
 */
export function updateThemeButton(buttonEl: Element | null, theme: AppTheme): void {
    if (!buttonEl) return;
    const icon = theme === 'dark' ? '🌙' : '☀️';
    const label = theme === 'dark' ? I18n.t('THEME_DARK') : I18n.t('THEME_LIGHT');
    const title = I18n.t('THEME_TOGGLE_TITLE');

    const iconEl = buttonEl.querySelector('.theme-btn-icon');
    const labelEl = buttonEl.querySelector('.theme-btn-label');
    if (iconEl) iconEl.textContent = icon;
    if (labelEl) labelEl.textContent = label;
    buttonEl.setAttribute('aria-label', title);
    buttonEl.setAttribute('title', title);
}

/**
 * Binds click toggling and theme change synchronization to a theme button element.
 */
export function setupThemeToggle(buttonEl: HTMLElement | null): () => void {
    if (!buttonEl) return () => {};
    updateThemeButton(buttonEl, getCurrentTheme());

    const onClick = (e: Event) => {
        e.preventDefault();
        toggleTheme();
    };
    buttonEl.addEventListener(HTTP_EVENT_CLICK, onClick);

    const unsubscribe = onThemeChange((newTheme) => {
        updateThemeButton(buttonEl, newTheme);
    });

    return () => {
        buttonEl.removeEventListener(HTTP_EVENT_CLICK, onClick);
        unsubscribe();
    };
}
