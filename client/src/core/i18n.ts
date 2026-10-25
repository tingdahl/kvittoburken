import { I18n as BaseI18n } from '@tingdahl/tsutils/i18n';
import { ASSETS_BASE_URL } from './common.js';

const localeMap: Record<string, string> = {
    sv: '/locales/sv.json',
};

export class I18n extends BaseI18n {
    static async load(lang: string = 'sv'): Promise<void> {
        try {
            const relPath = localeMap[lang] || `/locales/${lang}.json`;
            await super.load(`${ASSETS_BASE_URL}${relPath}`);
        } catch (err) {
            console.error('I18n loading failed:', err);
        }
    }
}
