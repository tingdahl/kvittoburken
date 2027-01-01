import { I18n } from "./core/i18n.js";
import { MenuManager } from "./core/menu.js";
import { PageManager } from "@tingdahl/tsutils/ui";
import { HeaderHandler } from "./core/header.js";
import { AuthManager } from "./core/auth.js";
import { getCapabilities } from "./core/capabilities.js";
import { createClientLogger } from "./core/client_logger.js";
import { initTheme } from "./core/theme_manager.js";
import { API_BASE_PATH } from "./core/common.js";
import { CompanyManager, isCompanyDeleted } from "./features/company/company_manager.js";
import { CacheSync, CACHE_DOMAIN_COMPANIES, CACHE_DOMAIN_USERS } from "./core/cache_sync.js";
import * as proto from "./proto/compiled_proto.js";
import { setupProtoLogging } from "@tingdahl/tsutils/proto";
import { appExtension } from "@app-extension";
import { applyReadOnlyControlState } from "./core/read_only.js";
import {
    parseAppRoute,
    buildAppPath,
    hasPreservableDeepLink,
    PANEL_SIGN_IN,
    PANEL_SELECT_COMPANY,
    PANEL_COMPANY_SUMMARY,
    PANEL_TRANSACTIONS,
    type ParsedRoute,
    type HistoryRouteState,
} from "./core/router.js";

// Initialize protobuf debug logging
setupProtoLogging(proto);

//Global variables
var companyManager = new CompanyManager(getToken, companySelectionChanged);
let navigationMode: 'push' | 'replace' | 'pop' = 'replace';
let activeTransactionId: number | null = null;
let pendingTransactionId: number | null = null;
let isUserAuthenticated = false;
let transactionsPageInstance: { openTransaction: (id: number | null) => Promise<void> } | null = null;
let initialRoute: ParsedRoute = parseAppRoute(window.location.pathname);
let lastAppliedReadOnly: boolean | null = null;

function consumePendingTransactionId(): number | null {
    const txId = pendingTransactionId;
    pendingTransactionId = null;
    return txId;
}

function syncHistory(
    panelId: string,
    companyId: string | null,
    transactionId: number | null,
    mode: 'push' | 'replace'
): void {
    if (typeof window === 'undefined' || !window.history) return;

    let effectiveMode = mode;
    let targetPath: string;
    if (panelId === PANEL_SIGN_IN) {
        const currentRoute = parseAppRoute(window.location.pathname);
        targetPath = hasPreservableDeepLink(currentRoute)
            ? window.location.pathname
            : buildAppPath(PANEL_SIGN_IN);
        effectiveMode = 'replace';
    } else {
        targetPath = buildAppPath(panelId, companyId, transactionId);
    }

    if (effectiveMode === 'push' && window.location.pathname === targetPath) {
        return;
    }

    const search = effectiveMode === 'replace' ? window.location.search : '';
    const targetUrl = `${targetPath}${search}`;
    const state: HistoryRouteState = { panelId, companyId, transactionId };
    try {
        if (effectiveMode === 'replace') {
            window.history.replaceState(state, '', targetUrl);
        } else {
            window.history.pushState(state, '', targetUrl);
        }
    } catch {
        // Ignore SecurityError in restricted environments
    }
}

function handleTransactionSelected(transactionId: number | null, replace: boolean = false): void {
    activeTransactionId = transactionId;
    const companyId = companyManager.getCompanyId();
    if (!companyId || pageManager.getActivePanelId() !== PANEL_TRANSACTIONS) {
        return;
    }
    syncHistory(PANEL_TRANSACTIONS, companyId, transactionId, replace ? 'replace' : 'push');
}


const authManager = new AuthManager(showError);
const clientLogger = createClientLogger({ getToken });
const pageManager = new PageManager('main-content');
const menuManager = new MenuManager();
const headerHandler = new HeaderHandler(authManager, companyManager, pageManager);

// Register pages with lazy loading
pageManager.registerPage(PANEL_COMPANY_SUMMARY, async () => {
    const { CompanySummaryPage } = await import('./features/company/company_summary_page.js');
    return new CompanySummaryPage(companyManager, pageManager);
});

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

pageManager.registerPage(PANEL_TRANSACTIONS, async () => {
    const { TransactionPage } = await import('./features/accounting/transactions_page.js');
    const page = new TransactionPage(companyManager.getAccountingManager(), pageManager, {
        onTransactionSelected: handleTransactionSelected,
        consumePendingTransactionId,
    });
    transactionsPageInstance = page;
    return page;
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

pageManager.registerPage(PANEL_SIGN_IN, async () => {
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

async function handlePopState(): Promise<void> {
    menuManager.closeMobileMenu();

    if (!isUserAuthenticated) {
        navigationMode = 'replace';
        activeTransactionId = null;
        pendingTransactionId = null;
        await pageManager.showPanel(PANEL_SIGN_IN);
        return;
    }

    const route = parseAppRoute(window.location.pathname);
    if (route.kind === 'companies') {
        navigationMode = 'pop';
        activeTransactionId = null;
        pendingTransactionId = null;
        await pageManager.showPanel(PANEL_SELECT_COMPANY);
        return;
    }

    if (route.kind === 'company') {
        try {
            const companiesList = await companyManager.getCompanies(false);
            const match = companiesList.find(
                c => String(c.id) === route.companyId && !isCompanyDeleted(c)
            );
            if (!match) {
                navigationMode = 'replace';
                activeTransactionId = null;
                pendingTransactionId = null;
                await pageManager.showPanel(PANEL_SELECT_COMPANY);
                return;
            }
        } catch {
            navigationMode = 'replace';
            activeTransactionId = null;
            pendingTransactionId = null;
            await pageManager.showPanel(PANEL_SELECT_COMPANY);
            return;
        }

        activeTransactionId = route.panelId === PANEL_TRANSACTIONS ? route.transactionId : null;
        if (String(companyManager.getCompanyId() ?? '') !== route.companyId) {
            pendingTransactionId = activeTransactionId;
            navigationMode = 'pop';
            companyManager.selectCompany(route.companyId, route.panelId);
            return;
        }

        if (
            route.panelId === PANEL_TRANSACTIONS &&
            pageManager.getActivePanelId() === PANEL_TRANSACTIONS &&
            transactionsPageInstance
        ) {
            await transactionsPageInstance.openTransaction(route.transactionId);
            return;
        }

        pendingTransactionId = activeTransactionId;
        navigationMode = 'pop';
        await pageManager.showPanel(route.panelId);
        return;
    }

    navigationMode = 'replace';
    activeTransactionId = null;
    pendingTransactionId = null;
    if (companyManager.getCompanyId() && companyManager.getCompanyDetails()) {
        await pageManager.showPanel(PANEL_COMPANY_SUMMARY);
    } else {
        await pageManager.showPanel(PANEL_SELECT_COMPANY);
    }
}

async function init(): Promise<void> {
    clientLogger.start();
    menuManager.init();
    menuManager.setMenuItemClickedCallback((pageId: string) => {
        activeTransactionId = null;
        pendingTransactionId = null;
        pageManager.showPanel(pageId);
    });

    pageManager.onPanelShown = (pageId: string) => {
        hideStatusStates();
        menuManager.setSelectedItem(pageId);

        const mode = navigationMode;
        navigationMode = 'push';
        if (mode === 'pop') {
            return;
        }
        if (pageId !== PANEL_TRANSACTIONS) {
            activeTransactionId = null;
        }
        const companyId = companyManager.getCompanyId();
        const txId = pageId === PANEL_TRANSACTIONS ? activeTransactionId : null;
        syncHistory(pageId, companyId, txId, mode);
    };

    window.addEventListener('popstate', () => {
        void handlePopState();
    });

    try {
        initTheme();
        await authManager.init();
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
        initialRoute = parseAppRoute(window.location.pathname);
        isUserAuthenticated = isAuthenticated;

        if (isAuthenticated) {
            if (getCapabilities().mode === 'server') {
                clientLogger.setReady(true);
            }
            await headerHandler.refresh();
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
            applyExtensionState(companyManager.getCompanyId());

            try {
                const companiesList = await companyManager.getCompanies(true);
                if (invitedCompanyId) {
                    const targetPanel =
                        initialRoute.kind === 'company' && initialRoute.companyId === invitedCompanyId
                            ? initialRoute.panelId
                            : undefined;
                    if (targetPanel === PANEL_TRANSACTIONS && initialRoute.kind === 'company') {
                        activeTransactionId = initialRoute.transactionId;
                        pendingTransactionId = activeTransactionId;
                    }
                    companyManager.selectCompany(invitedCompanyId, targetPanel);
                } else if (initialRoute.kind === 'companies') {
                    menuManager.disableMenus(true);
                    await pageManager.showPanel(PANEL_SELECT_COMPANY);
                    return;
                } else if (initialRoute.kind === 'company') {
                    const targetCompanyId = initialRoute.companyId;
                    const targetPanelId = initialRoute.panelId;
                    const urlCompany = companiesList.find(
                        c => String(c.id) === targetCompanyId && !isCompanyDeleted(c)
                    );
                    if (urlCompany) {
                        activeTransactionId =
                            targetPanelId === PANEL_TRANSACTIONS ? initialRoute.transactionId : null;
                        pendingTransactionId = activeTransactionId;
                        companyManager.selectCompany(targetCompanyId, targetPanelId);
                    } else {
                        menuManager.disableMenus(true);
                        await pageManager.showPanel(PANEL_SELECT_COMPANY);
                        return;
                    }
                } else {
                    const hasSelected = companyManager.initSavedCompany();
                    if (!companiesList || companiesList.length === 0 || !hasSelected || !companyManager.getCompanyDetails()) {
                        menuManager.disableMenus(true);
                        await pageManager.showPanel(PANEL_SELECT_COMPANY);
                        return;
                    }
                }
            } catch (e) {
                console.error("Error auto-fetching companies for redirect:", e);
                menuManager.disableMenus(true);
                await pageManager.showPanel(PANEL_SELECT_COMPANY);
                return;
            }
        }
        else {
            await headerHandler.refresh();
            // Not authenticated — show login button
            navigationMode = 'replace';
            await pageManager.showPanel(PANEL_SIGN_IN);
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
        await headerHandler.refresh();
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
    const changed = lastAppliedReadOnly !== null && lastAppliedReadOnly !== readOnly;
    lastAppliedReadOnly = readOnly;

    document.body.classList.toggle('read-only', readOnly);
    applyReadOnlyControlState(document, readOnly);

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

    if (changed) {
        void pageManager.refreshActivePanel();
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
