import { describe, it, expect, beforeEach } from 'vitest';
import { appExtension } from '@app-extension';

describe('AppExtension OSS no-op default', () => {
    beforeEach(() => {
        document.body.innerHTML = '';
    });

    it('permits writes (isReadOnly returns false) by default', async () => {
        await appExtension.onCompanyChanged('123');
        expect(appExtension.isReadOnly('123')).toBe(false);
        expect(appExtension.isReadOnly(null)).toBe(false);
    });

    it('leaves extension placeholder slots empty', () => {
        const headerSlot = document.createElement('div');
        const bannerSlot = document.createElement('div');
        const settingsSlot = document.createElement('div');

        appExtension.renderHeaderSlot(headerSlot);
        appExtension.renderBannerSlot(bannerSlot);
        appExtension.renderCompanySettingsSlot(settingsSlot, '123');

        expect(headerSlot.innerHTML).toBe('');
        expect(bannerSlot.innerHTML).toBe('');
        expect(settingsSlot.innerHTML).toBe('');
    });
});
