import { describe, it, expect } from 'vitest';
import {
    parseAppRoute,
    buildAppPath,
    hasPreservableDeepLink,
    COMPANY_PANEL_SLUGS,
    PANEL_SIGN_IN,
    PANEL_SELECT_COMPANY,
    PANEL_COMPANY_SUMMARY,
    PANEL_TRANSACTIONS,
    ROUTE_SIGN_IN,
    ROUTE_COMPANIES,
} from './router.js';

describe('router', () => {
    describe('parseAppRoute', () => {
        it('treats root, /app, /app/, and /app.html as root', () => {
            for (const path of ['', '/', '/app', '/app/', '/app.html', '/app.html/']) {
                expect(parseAppRoute(path)).toEqual({ kind: 'root' });
            }
        });

        it('parses global sign-in and companies routes', () => {
            expect(parseAppRoute('/app/sign-in')).toEqual({ kind: 'sign-in' });
            expect(parseAppRoute('/app/sign-in/')).toEqual({ kind: 'sign-in' });
            expect(parseAppRoute('/app/companies')).toEqual({ kind: 'companies' });
            expect(parseAppRoute('/app/companies/')).toEqual({ kind: 'companies' });
        });

        it('defaults /app/<companyId> to company summary', () => {
            expect(parseAppRoute('/app/12')).toEqual({
                kind: 'company',
                companyId: '12',
                panelId: PANEL_COMPANY_SUMMARY,
                transactionId: null,
            });
            expect(parseAppRoute('/app/12/')).toEqual({
                kind: 'company',
                companyId: '12',
                panelId: PANEL_COMPANY_SUMMARY,
                transactionId: null,
            });
        });

        it('parses company panel slugs including nested paths', () => {
            expect(parseAppRoute('/app/12/transactions')).toEqual({
                kind: 'company',
                companyId: '12',
                panelId: PANEL_TRANSACTIONS,
                transactionId: null,
            });
            expect(parseAppRoute('/app/12/transactions/')).toEqual({
                kind: 'company',
                companyId: '12',
                panelId: PANEL_TRANSACTIONS,
                transactionId: null,
            });
            expect(parseAppRoute('/app/12/settings/company')).toEqual({
                kind: 'company',
                companyId: '12',
                panelId: 'company-settings-panel',
                transactionId: null,
            });
        });

        it('parses transaction detail routes with positive numeric IDs', () => {
            expect(parseAppRoute('/app/12/transaction/99')).toEqual({
                kind: 'company',
                companyId: '12',
                panelId: PANEL_TRANSACTIONS,
                transactionId: 99,
            });
            expect(parseAppRoute('/app/12/transaction/99/')).toEqual({
                kind: 'company',
                companyId: '12',
                panelId: PANEL_TRANSACTIONS,
                transactionId: 99,
            });
        });

        it('falls back to company summary for unknown subpaths or transaction ID 0', () => {
            expect(parseAppRoute('/app/12/nonexistent')).toEqual({
                kind: 'company',
                companyId: '12',
                panelId: PANEL_COMPANY_SUMMARY,
                transactionId: null,
            });
            expect(parseAppRoute('/app/12/transaction/0')).toEqual({
                kind: 'company',
                companyId: '12',
                panelId: PANEL_COMPANY_SUMMARY,
                transactionId: null,
            });
        });

        it('falls back to root for non-numeric company IDs and unknown top-level paths', () => {
            expect(parseAppRoute('/app/abc/transactions')).toEqual({ kind: 'root' });
            expect(parseAppRoute('/other/path')).toEqual({ kind: 'root' });
        });
    });

    describe('buildAppPath', () => {
        it('builds sign-in and companies routes', () => {
            expect(buildAppPath(PANEL_SIGN_IN)).toBe(ROUTE_SIGN_IN);
            expect(buildAppPath(PANEL_SIGN_IN, '12')).toBe(ROUTE_SIGN_IN);
            expect(buildAppPath(PANEL_SELECT_COMPANY)).toBe(ROUTE_COMPANIES);
            expect(buildAppPath(PANEL_SELECT_COMPANY, '12')).toBe(ROUTE_COMPANIES);
        });

        it('builds company-scoped panel routes and falls back when companyId is missing', () => {
            for (const [panelId, slug] of Object.entries(COMPANY_PANEL_SLUGS)) {
                expect(buildAppPath(panelId, '42')).toBe(`/app/42/${slug}`);
            }
            expect(buildAppPath(PANEL_TRANSACTIONS, null)).toBe(ROUTE_COMPANIES);
            expect(buildAppPath('unknown-panel', '42')).toBe('/app/42/summary');
        });

        it('builds transaction detail route only for valid positive integer IDs on transactions panel', () => {
            expect(buildAppPath(PANEL_TRANSACTIONS, '42', 7)).toBe('/app/42/transaction/7');
            expect(buildAppPath(PANEL_TRANSACTIONS, '42', null)).toBe('/app/42/transactions');
            expect(buildAppPath(PANEL_TRANSACTIONS, '42', 0)).toBe('/app/42/transactions');
            expect(buildAppPath(PANEL_TRANSACTIONS, '42', -3)).toBe('/app/42/transactions');
            expect(buildAppPath(PANEL_COMPANY_SUMMARY, '42', 7)).toBe('/app/42/summary');
        });

        it('round-trips all company panel slugs and transaction detail routes', () => {
            for (const panelId of Object.keys(COMPANY_PANEL_SLUGS)) {
                const path = buildAppPath(panelId, '101');
                expect(parseAppRoute(path)).toEqual({
                    kind: 'company',
                    companyId: '101',
                    panelId,
                    transactionId: null,
                });
            }

            const txPath = buildAppPath(PANEL_TRANSACTIONS, '101', 55);
            expect(parseAppRoute(txPath)).toEqual({
                kind: 'company',
                companyId: '101',
                panelId: PANEL_TRANSACTIONS,
                transactionId: 55,
            });
        });
    });

    describe('hasPreservableDeepLink', () => {
        it('returns true for company and companies routes only', () => {
            expect(hasPreservableDeepLink({ kind: 'root' })).toBe(false);
            expect(hasPreservableDeepLink({ kind: 'sign-in' })).toBe(false);
            expect(hasPreservableDeepLink({ kind: 'companies' })).toBe(true);
            expect(
                hasPreservableDeepLink({
                    kind: 'company',
                    companyId: '12',
                    panelId: PANEL_TRANSACTIONS,
                    transactionId: 4,
                })
            ).toBe(true);
        });
    });
});
