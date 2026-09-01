import { ASSETS_BASE_URL } from './common.js';

const localeMap: Record<string, string> = {
    sv: '/locales/sv.json',
};

export class I18n {
    private static translations: Record<string, string> = {};

    static setTranslations(dict: Record<string, string>): void {
        this.translations = { ...dict };
    }

    static async load(lang: string = 'sv'): Promise<void> {
        try {
            const relPath = localeMap[lang] || `/locales/${lang}.json`;
            const response = await fetch(`${ASSETS_BASE_URL}${relPath}`);
            if (!response.ok) throw new Error(`Failed to load ${lang} translations`);
            this.translations = await response.json();
            this.translatePage();
        } catch (err) {
            console.error('I18n loading failed:', err);
        }
    }

    static t(key: string, replacements?: Record<string, string | number>, defaultValue?: string): string {
        let text = this.translations[key] ?? defaultValue ?? key;
        if (replacements) {
            for (const [k, v] of Object.entries(replacements)) {
                text = text.replace(new RegExp(`\\{${k}\\}`, 'g'), String(v));
            }
        }
        return text;
    }

    static translatePage(): void {
        document.querySelectorAll('[data-i18n]').forEach(el => {
            const key = el.getAttribute('data-i18n');
            if (key) {
                if (el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement) {
                    el.placeholder = this.t(key);
                } else {
                    el.textContent = this.t(key);
                }
            }
        });
    }
}
