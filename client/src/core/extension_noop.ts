import type { AppExtension } from './extension.js';

/** Default open-source no-op extension: full read/write access and empty UI slots. */
export const appExtension: AppExtension = {
    async init() {},
    async onCompanyChanged() {},
    isReadOnly() {
        return false;
    },
    renderHeaderSlot() {},
    renderBannerSlot() {},
    renderCompanySettingsSlot() {},
};
