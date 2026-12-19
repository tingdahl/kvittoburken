export const APP_BASE_PATH = '/app' as const;
export const LEGACY_APP_HTML_PATH = '/app.html' as const;
export const ROUTE_SIGN_IN = '/app/sign-in' as const;
export const ROUTE_COMPANIES = '/app/companies' as const;
export const TRANSACTION_DETAIL_PREFIX = 'transaction' as const;

export const PANEL_SIGN_IN = 'sign-in-panel' as const;
export const PANEL_SELECT_COMPANY = 'select-company-panel' as const;
export const PANEL_COMPANY_SUMMARY = 'company-summary-panel' as const;
export const PANEL_TRANSACTIONS = 'transactions-panel' as const;

export const COMPANY_PANEL_SLUGS: Record<string, string> = {
    'company-summary-panel': 'summary',
    'inbox-panel': 'inbox',
    'transactions-panel': 'transactions',
    'add-transaction-panel': 'transactions/new',
    'balance-sheet-panel': 'balance-sheet',
    'pnl-sheet-panel': 'pnl',
    'company-settings-panel': 'settings/company',
    'accounting-settings-panel': 'settings/accounting',
    'chart-of-accounts-panel': 'settings/accounts',
    'bank-accounts-panel': 'settings/bank-accounts',
    'initial-balance-panel': 'settings/initial-balance',
    'audit-panel': 'settings/audit',
};

const SLUG_TO_COMPANY_PANEL: Record<string, string> = Object.fromEntries(
    Object.entries(COMPANY_PANEL_SLUGS).map(([panelId, slug]) => [slug, panelId])
);

export interface HistoryRouteState {
    panelId: string;
    companyId: string | null;
    transactionId: number | null;
}

export type ParsedRoute =
    | { kind: 'root' }
    | { kind: 'sign-in' }
    | { kind: 'companies' }
    | { kind: 'company'; companyId: string; panelId: string; transactionId: number | null };

function normalizePathname(pathname: string): string {
    const trimmed = pathname.replace(/\/+$/, '');
    return trimmed === '' ? '/' : trimmed;
}

/**
 * Parses a browser pathname under /app into a structured application route.
 */
export function parseAppRoute(pathname: string): ParsedRoute {
    const normalized = normalizePathname(pathname);

    if (normalized === '/' || normalized === APP_BASE_PATH || normalized === LEGACY_APP_HTML_PATH) {
        return { kind: 'root' };
    }
    if (normalized === ROUTE_SIGN_IN) {
        return { kind: 'sign-in' };
    }
    if (normalized === ROUTE_COMPANIES) {
        return { kind: 'companies' };
    }

    const companyMatch = normalized.match(/^\/app\/(\d+)(?:\/(.*))?$/);
    if (companyMatch) {
        const companyId = companyMatch[1];
        const rest = (companyMatch[2] || '').replace(/\/+$/, '');
        if (rest === '') {
            return {
                kind: 'company',
                companyId,
                panelId: PANEL_COMPANY_SUMMARY,
                transactionId: null,
            };
        }

        const txMatch = rest.match(/^transaction\/(\d+)$/);
        if (txMatch) {
            const transactionId = Number.parseInt(txMatch[1], 10);
            if (Number.isInteger(transactionId) && transactionId > 0) {
                return {
                    kind: 'company',
                    companyId,
                    panelId: PANEL_TRANSACTIONS,
                    transactionId,
                };
            }
        }

        const panelId = SLUG_TO_COMPANY_PANEL[rest] || PANEL_COMPANY_SUMMARY;
        return {
            kind: 'company',
            companyId,
            panelId,
            transactionId: null,
        };
    }

    return { kind: 'root' };
}

/**
 * Builds the canonical URL pathname for a panel, optional company ID, and optional transaction ID.
 */
export function buildAppPath(
    panelId: string,
    companyId?: string | null,
    transactionId?: number | null
): string {
    if (panelId === PANEL_SIGN_IN) {
        return ROUTE_SIGN_IN;
    }
    if (panelId === PANEL_SELECT_COMPANY) {
        return ROUTE_COMPANIES;
    }

    if (companyId) {
        const encodedCompanyId = encodeURIComponent(companyId);
        if (
            panelId === PANEL_TRANSACTIONS &&
            transactionId != null &&
            Number.isInteger(transactionId) &&
            transactionId > 0
        ) {
            return `${APP_BASE_PATH}/${encodedCompanyId}/${TRANSACTION_DETAIL_PREFIX}/${transactionId}`;
        }
        const slug = COMPANY_PANEL_SLUGS[panelId] || COMPANY_PANEL_SLUGS[PANEL_COMPANY_SUMMARY];
        return `${APP_BASE_PATH}/${encodedCompanyId}/${slug}`;
    }

    return ROUTE_COMPANIES;
}

/**
 * Returns true if the route represents a deep link that should survive sign-in redirects.
 */
export function hasPreservableDeepLink(route: ParsedRoute): boolean {
    return route.kind === 'company' || route.kind === 'companies';
}
