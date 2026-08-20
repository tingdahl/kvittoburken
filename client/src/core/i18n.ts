export class I18n {
    private static translations: Record<string, string> = {};

    static async load(lang: string = 'sv'): Promise<void> {
        try {
            const response = await fetch(`/locales/${lang}.json`);
            if (!response.ok) throw new Error(`Failed to load ${lang} translations`);
            this.translations = await response.json();
            this.translatePage();
        } catch (err) {
            console.error('I18n loading failed:', err);
        }
    }

    static t(key: string): string {
        return this.translations[key] || key;
    }

    static translatePage(): void {
        document.querySelectorAll('[data-i18n]').forEach(el => {
            const key = el.getAttribute('data-i18n');
            if (key) {
                if (el instanceof HTMLInputElement && el.placeholder) {
                    el.placeholder = this.t(key);
                } else {
                    el.textContent = this.t(key);
                }
            }
        });
    }
}
