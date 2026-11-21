import type { PageManager } from '@tingdahl/tsutils/ui';
import type { AuthManager } from './auth.js';
import type { CompanyManager } from '../features/company/company_manager.js';

export interface ExtensionContext {
    authManager: AuthManager;
    companyManager: CompanyManager;
    pageManager: PageManager;
    getToken: () => Promise<string | null>;
    notifyReadOnlyChanged: () => void;
}

/**
 * Extension contract implemented by commercial/hosted addons (swapped at build
 * time via the @app-extension alias) and by extension_noop.ts in OSS mode.
 */
export interface AppExtension {
    init(ctx: ExtensionContext): Promise<void>;
    onCompanyChanged(companyId: string | null): Promise<void>;
    isReadOnly(companyId: string | null): boolean;
    renderHeaderSlot(container: HTMLElement): void;
    renderBannerSlot(container: HTMLElement): void;
    renderCompanySettingsSlot(container: HTMLElement, companyId: string): void;
}
