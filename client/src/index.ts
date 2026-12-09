import { I18n } from "./core/i18n.js";
import { MenuManager } from "./core/menu.js";
import { PageManager, PanelHandler } from "@tingdahl/tsutils/ui";
import { HeaderHandler } from "./core/header.js";
import { AuthManager } from "./core/auth.js";
import { initTheme } from "./core/theme_manager.js";
import { loadCapabilities, getCapabilities } from "./core/capabilities.js";
import { API_BASE_PATH } from "./core/common.js";
import { CompanyManager } from "./features/company/company_manager.js";
import { CacheSync, CACHE_DOMAIN_COMPANIES, CACHE_DOMAIN_USERS } from "./core/cache_sync.js";
import * as proto from "./proto/compiled_proto.js";
import { setupProtoLogging } from "@tingdahl/tsutils/proto";
import { appExtension } from "@app-extension";

// Initialize protobuf debug logging
setupProtoLogging(proto);

const signInPanelId: string = 'sign-in-panel';

//Global variables
var companyManager = new CompanyManager(getToken, companySelectionChanged);


const authManager = new AuthManager(showError);
const pageManager = new PageManager('main-content');
const menuManager = new MenuManager();
const headerHandler = new HeaderHandler(authManager, companyManager, pageManager);

// Register pages with lazy loading
pageManager.registerPage('company-summary-panel', async () => new PanelHandler('company-summary-panel'));

pageManager.registerPage('select-company-panel', async () => {
    const { CompanySelectionPage } = await import('./features/company/company_selection_page.js');
    return new CompanySelectionPage(companyManager, pageManager);
});

pageManager.registerPage('inbox-panel', async () => {
    const { InboxPage } = await import('./features/files/inbox_page.js');
    return new InboxPage(
        companyManager.getFilesManager(),
        companyManager.getBankingManager(),
        companyManager,
        pageManager
    );
});

pageManager.registerPage('company-settings-panel', async () => {
    const { CompanySettingsPage } = await import('./features/company/company_settings_page.js');
    return new CompanySettingsPage(companyManager, authManager);
});

pageManager.registerPage('accounting-settings-panel', async () => {
    const { AccountingSettingsPage } = await import('./features/accounting/accounting_settings_page.js');
    return new AccountingSettingsPage(companyManager.getAccountingManager());
});

pageManager.registerPage('chart-of-accounts-panel', async () => {
    const { ChartOfAccountsPage } = await import('./features/accounting/accounts_page.js');
    return new ChartOfAccountsPage(companyManager.getAccountingManager());
});

pageManager.registerPage('bank-accounts-panel', async () => {
    const { BankAccountsPage } = await import('./features/banking/bank_accounts_page.js');
    return new BankAccountsPage(companyManager.getBankingManager(), companyManager.getAccountingManager(), companyManager);
});

pageManager.registerPage('transactions-panel', async () => {
    const { TransactionPage } = await import('./features/accounting/transactions_page.js');
    return new TransactionPage(companyManager.getAccountingManager(), pageManager);
});


pageManager.registerPage('add-transaction-panel', async () => {
    const { AddTransactionPage } = await import('./features/accounting/add_transaction/add_transaction_page.js');
    return new AddTransactionPage(companyManager.getAccountingManager(), pageManager);
});

pageManager.registerPage('balance-sheet-panel', async () => {
    const { BalanceSheetPage } = await import('./features/accounting/reports/balance_sheet_page.js');
    return new BalanceSheetPage(companyManager.getAccountingManager());
});

pageManager.registerPage('pnl-sheet-panel', async () => {
    const { PnLPage } = await import('./features/accounting/reports/pnl_page.js');
    return new PnLPage(companyManager.getAccountingManager());
});

pageManager.registerPage('initial-balance-panel', async () => {
    const { InitialBalancePage } = await import('./features/accounting/initial_balance/initial_balance_page.js');
    return new InitialBalancePage(companyManager.getAccountingManager(), pageManager);
});

pageManager.registerPage('audit-panel', async () => {
    const { AuditPage } = await import('./features/company/audit_page.js');
    return new AuditPage(companyManager);
});

pageManager.registerPage('storage-settings-panel', async () => {
    const { StorageSettingsPage } = await import('./features/company/storage_settings_page.js');
    return new StorageSettingsPage(async () => {
        companyManager.clearSelection();
        headerHandler.refresh();
        const companiesList = await companyManager.getCompanies(true);
        const hasSelected = companyManager.initSavedCompany();
        if (!companiesList || companiesList.length === 0 || !hasSelected || !companyManager.getCompanyDetails()) {
            menuManager.disableMenus(true);
            await pageManager.showPanel(companyManager.selectCompanyPanelId);
            return;
        }
        menuManager.disableMenus(false);
    });
});

pageManager.registerPage(signInPanelId, async () => {
    const { SignInPanelHandler } = await import('./core/auth.js');
    return new SignInPanelHandler(authManager);
});

function showError(msg?: string): void {
    const loadingEl = document.getElementById('loading-state');
    if (loadingEl) {
        loadingEl.classList.add('hidden');
        loadingEl.style.display = 'none';
    }
    const el = document.getElementById('error-state')!;
    if (msg) {
        const p = el.querySelector('p');
        if (p) p.textContent = msg;
    }
    el.classList.remove('hidden');
    el.style.display = 'flex';
}

function hideStatusStates(): void {
    for (const id of ['loading-state', 'error-state']) {
        const el = document.getElementById(id);
        if (el) {
            el.classList.add('hidden');
            el.style.display = 'none';
        }
    }
}

async function init(): Promise<void> {
    menuManager.init();
    menuManager.setMenuItemClickedCallback((pageId: string) => {
        pageManager.showPanel(pageId);
    });

    pageManager.onPanelShown = (pageId: string) => {
        hideStatusStates();
        menuManager.setSelectedItem(pageId);
    };

    try {
        initTheme();
        const caps = await loadCapabilities();
        if (caps.storage_management) {
            document.getElementById('storage-menu-item')?.classList.remove('hidden');
        }
        if (caps.auth_required) {
            await authManager.init();
        }
        await I18n.load('sv'); // Default to Swedish as requested
        await headerHandler.init();
        await pageManager.init();

        // Listen for cross-tab cache invalidation events
        CacheSync.onInvalidate(async (payload) => {
            const currentCompanyId = companyManager.getCompanyId();
            if (!payload.companyId || String(payload.companyId) === String(currentCompanyId)) {
                await pageManager.refreshActivePanel();
                if (payload.domain === CACHE_DOMAIN_COMPANIES || payload.domain === CACHE_DOMAIN_USERS) {
                    headerHandler.refresh();
                }
            }
        });

        // Default to disabled menus until authenticated and company selected
        menuManager.disableMenus(true);

        // Establish session (handles OIDC callback + existing sessions + fetches /api/v1/users/me)
        const isAuthenticated = await authManager.establishSession();

        if (isAuthenticated) {
            // Accept pending ?invite=<token> if user was already logged in
            const urlParams = new URLSearchParams(window.location.search);
            const pendingInvite = urlParams.get('invite');
            let invitedCompanyId: string | null = null;
            if (pendingInvite) {
                try {
                    const token = await getToken();
                    const resp = await fetch(`${API_BASE_PATH}/invitations/accept`, {
                        method: 'POST',
                        headers: {
                            'Content-Type': 'application/json',
                            ...(token ? { Authorization: `Bearer ${token}` } : {}),
                        },
                        body: JSON.stringify({ token: pendingInvite }),
                    });
                    if (resp.ok) {
                        const res = await resp.json();
                        if (res?.company_id != null) {
                            invitedCompanyId = String(res.company_id);
                        }
                        await authManager.refreshCurrentUser();
                    }
                } catch (e) {
                    console.warn('Failed to accept pending invite:', e);
                }
                urlParams.delete('invite');
                const cleanSearch = urlParams.toString();
                window.history.replaceState({}, '', `${window.location.pathname}${cleanSearch ? `?${cleanSearch}` : ''}`);
            }

            const inviteResult = authManager.consumeInviteResult();
            if (inviteResult?.targetId) {
                invitedCompanyId = inviteResult.targetId;
            }

            await appExtension.init({
                authManager,
                companyManager,
                pageManager,
                getToken,
                notifyReadOnlyChanged: () => applyExtensionState(companyManager.getCompanyId()),
            });

            if (getCapabilities().storage_management && !getCapabilities().storage_configured) {
                menuManager.disableMenus(true);
                await pageManager.showPanel('storage-settings-panel');
                return;
            }
            try {
                const companiesList = await companyManager.getCompanies(true);
                if (invitedCompanyId) {
                    companyManager.selectCompany(invitedCompanyId);
                }
                const hasSelected = invitedCompanyId ? true : companyManager.initSavedCompany();

                if (!companiesList || companiesList.length === 0 || !hasSelected || !companyManager.getCompanyDetails()) {
                    menuManager.disableMenus(true);
                    await pageManager.showPanel(companyManager.selectCompanyPanelId);
                    return;
                }
            } catch (e) {
                console.error("Error auto-fetching companies for redirect:", e);
                menuManager.disableMenus(true);
                await pageManager.showPanel(companyManager.selectCompanyPanelId);
                return;
            }
        }
        else {
            // Not authenticated — show login button
            await pageManager.showPanel(signInPanelId);
        }

    } catch (e: any) {
        console.error("Initialization failed:", e);
        showError(e?.message || undefined);
    }
}

async function companySelectionChanged(companyId: string, targetPanelId?: string): Promise<void> {
    const companyDetails = companyManager.getCompanyDetails();
    if (!companyDetails) {
        applyExtensionState(null);
        pageManager.showPanel(companyManager.selectCompanyPanelId);
        return;
    }

    if (authManager.getRole(companyId) === null) {
        await authManager.refreshCurrentUser();
    }

    await appExtension.onCompanyChanged(companyId);
    applyExtensionState(companyId);

    menuManager.disableMenus(false);
    pageManager.showPanel(targetPanelId || companyManager.companySummaryPanelId);
    headerHandler.refresh();
}

function applyExtensionState(companyId: string | null): void {
    const readOnly = appExtension.isReadOnly(companyId);
    document.body.classList.toggle('read-only', readOnly);

    const headerSlot = document.getElementById('header-extension-slot');
    if (headerSlot) {
        headerSlot.innerHTML = '';
        appExtension.renderHeaderSlot(headerSlot);
    }

    const bannerSlot = document.getElementById('banner-extension-slot');
    if (bannerSlot) {
        bannerSlot.innerHTML = '';
        appExtension.renderBannerSlot(bannerSlot);
    }

    const settingsSlot = document.getElementById('company-settings-extension-slot');
    if (settingsSlot) {
        settingsSlot.innerHTML = '';
        if (companyId) {
            appExtension.renderCompanySettingsSlot(settingsSlot, companyId);
        }
    }
}

async function getToken(): Promise<string | null> {
    return await authManager.getIdToken();
}

// Setup initial load 
if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
} else {
    init();
}
