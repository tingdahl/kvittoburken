import { describe, it, expect, beforeEach, vi } from 'vitest';
import {
    getSystemPreferredTheme,
    getCurrentTheme,
    applyTheme,
    setTheme,
    toggleTheme,
    initTheme,
    setupThemeToggle,
} from './theme_manager.js';
import { STORAGE_THEME_PREFERENCE } from './common.js';
import { I18n } from './i18n.js';

function mockMatchMedia(prefersDark: boolean) {
    Object.defineProperty(window, 'matchMedia', {
        writable: true,
        configurable: true,
        value: vi.fn().mockImplementation((query: string) => ({
            matches: query === '(prefers-color-scheme: dark)' ? prefersDark : false,
            media: query,
            onchange: null,
            addEventListener: vi.fn(),
            removeEventListener: vi.fn(),
            addListener: vi.fn(),
            removeListener: vi.fn(),
            dispatchEvent: vi.fn(),
        })),
    });
}

describe('theme_manager', () => {
    beforeEach(() => {
        localStorage.clear();
        document.documentElement.removeAttribute('data-theme');
        document.body.removeAttribute('data-theme');
        document.head.querySelector('meta[name="color-scheme"]')?.remove();
        mockMatchMedia(false);
        I18n.setTranslations({
            THEME_LIGHT: 'Ljust',
            THEME_DARK: 'Mörkt',
            THEME_TOGGLE_TITLE: 'Växla mellan ljust och mörkt tema',
        });
    });

    it('defaults to OS prefers-color-scheme when localStorage is empty', () => {
        mockMatchMedia(false);
        expect(getSystemPreferredTheme()).toBe('light');
        expect(getCurrentTheme()).toBe('light');

        mockMatchMedia(true);
        expect(getSystemPreferredTheme()).toBe('dark');
        expect(getCurrentTheme()).toBe('dark');
    });

    it('persists and restores explicit setTheme and toggleTheme choices', () => {
        setTheme('dark');
        expect(localStorage.getItem(STORAGE_THEME_PREFERENCE)).toBe('dark');
        expect(getCurrentTheme()).toBe('dark');

        const toggled = toggleTheme();
        expect(toggled).toBe('light');
        expect(localStorage.getItem(STORAGE_THEME_PREFERENCE)).toBe('light');
        expect(getCurrentTheme()).toBe('light');
    });

    it('updates data-theme attributes and color-scheme meta tag via applyTheme and initTheme', () => {
        applyTheme('dark');
        expect(document.documentElement.getAttribute('data-theme')).toBe('dark');
        expect(document.body.getAttribute('data-theme')).toBe('dark');
        const meta = document.querySelector('meta[name="color-scheme"]') as HTMLMetaElement;
        expect(meta).not.toBeNull();
        expect(meta.content).toBe('dark');

        localStorage.setItem(STORAGE_THEME_PREFERENCE, 'light');
        const initial = initTheme();
        expect(initial).toBe('light');
        expect(document.documentElement.getAttribute('data-theme')).toBe('light');
        expect(meta.content).toBe('light');
    });

    it('setupThemeToggle binds click toggling and updates icon and label', () => {
        document.body.innerHTML = `
            <button type="button" id="theme-toggle-btn">
                <span class="theme-btn-icon"></span>
                <span class="theme-btn-label"></span>
            </button>
        `;
        const btn = document.getElementById('theme-toggle-btn')!;
        const cleanup = setupThemeToggle(btn);

        expect(btn.querySelector('.theme-btn-icon')!.textContent).toBe('☀️');
        expect(btn.querySelector('.theme-btn-label')!.textContent).toBe('Ljust');

        btn.click();
        expect(getCurrentTheme()).toBe('dark');
        expect(btn.querySelector('.theme-btn-icon')!.textContent).toBe('🌙');
        expect(btn.querySelector('.theme-btn-label')!.textContent).toBe('Mörkt');

        btn.click();
        expect(getCurrentTheme()).toBe('light');
        expect(btn.querySelector('.theme-btn-icon')!.textContent).toBe('☀️');
        expect(btn.querySelector('.theme-btn-label')!.textContent).toBe('Ljust');

        cleanup();
    });
});
