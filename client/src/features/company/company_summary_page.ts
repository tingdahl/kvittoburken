import { PanelHandler, PageManager } from "@tingdahl/tsutils/ui";
import { I18n } from "../../core/i18n.js";
import { CompanyManager } from "./company_manager.js";
import { AccountingCalculator, PnLReport } from "../accounting/reports/accounting_calculator.js";
import {
    getCurrencyString,
    getDateNumber,
    dateStringFromDateNumber,
    escapeHtml,
} from "../../core/utils.js";
import { accounting, banking, companies, files } from "../../proto/compiled_proto.js";
import { HTTP_EVENT_CLICK } from "../../core/common.js";
import { buildAppPath, PANEL_COMPANY_SUMMARY } from "../../core/router.js";

export const PANEL_PNL = 'pnl-sheet-panel' as const;
export const PANEL_INBOX = 'inbox-panel' as const;
export const PANEL_BALANCE_SHEET = 'balance-sheet-panel' as const;
export const PANEL_BANK_ACCOUNTS = 'bank-accounts-panel' as const;

export const PERIOD_YTD = 'ytd' as const;
export const PERIOD_QUARTER = 'quarter' as const;
export const PERIOD_MONTH = 'month' as const;

export type SummaryPnLPeriod = typeof PERIOD_YTD | typeof PERIOD_QUARTER | typeof PERIOD_MONTH;

export const SKATTEKONTO_ACCOUNT_NUMBER = 1630 as const;
export const BANK_CLASS_MIN = 1900 as const;
export const BANK_CLASS_MAX = 1999 as const;

const ID_PNL_CARD_BODY = 'summary-pnl-body' as const;
const ID_PNL_PERIOD_SELECT = 'summary-pnl-period-select' as const;
const ID_PNL_PERIOD_SUBTITLE = 'summary-pnl-period-subtitle' as const;
const ID_INBOX_CARD_BODY = 'summary-inbox-body' as const;
const ID_BANK_CARD_BODY = 'summary-bank-body' as const;
const DATA_TARGET_PANEL = 'data-target-panel' as const;

export interface SummaryPeriodRange {
    startDateId: number;
    endDateId: number;
    prevYearStartDateId?: number;
    prevYearEndDateId?: number;
}

interface LoadedAccountingData {
    accounts: accounting.IAccountProto[];
    transactions: accounting.ITransactionRowProto[];
    initialBalance: accounting.ITransactionRowProto | null;
}

function daysInMonth(year: number, month1Based: number): number {
    return new Date(year, month1Based, 0).getDate();
}

function toNumericInt64(value: number | { toNumber(): number } | null | undefined): number {
    if (value == null) return 0;
    if (typeof value === 'number') return Number.isFinite(value) ? value : 0;
    if (typeof value === 'object' && typeof value.toNumber === 'function') {
        const n = value.toNumber();
        return Number.isFinite(n) ? n : 0;
    }
    const n = Number(value);
    return Number.isFinite(n) ? n : 0;
}

/**
 * Computes date ranges (YYYYMMDD) for the selected Summary PnL period.
 * Only YTD provides a same-date-range prior-year comparison window.
 */
export function getPeriodDateRange(period: SummaryPnLPeriod, now: Date): SummaryPeriodRange {
    const year = now.getFullYear();
    const month = now.getMonth() + 1; // 1..12
    const day = now.getDate();
    const endDateId = year * 10000 + month * 100 + day;

    if (period === PERIOD_MONTH) {
        return {
            startDateId: year * 10000 + month * 100 + 1,
            endDateId,
        };
    }

    if (period === PERIOD_QUARTER) {
        const quarterStartMonth = Math.floor((month - 1) / 3) * 3 + 1;
        return {
            startDateId: year * 10000 + quarterStartMonth * 100 + 1,
            endDateId,
        };
    }

    // YTD with same-date-range comparison to previous year
    const prevYear = year - 1;
    const prevDay = Math.min(day, daysInMonth(prevYear, month));
    return {
        startDateId: year * 10000 + 101,
        endDateId,
        prevYearStartDateId: prevYear * 10000 + 101,
        prevYearEndDateId: prevYear * 10000 + month * 100 + prevDay,
    };
}

/**
 * Calculates rounded percentage change relative to |previous|.
 * Returns null when previous is 0 (division by zero avoided).
 */
export function calculateYoYPercentChange(current: number, previous: number): number | null {
    if (previous === 0) return null;
    return Math.round(((current - previous) / Math.abs(previous)) * 100);
}

/**
 * Returns the effective Unix ms timestamp of the last statement import for an account.
 * Prefers lastStatementImportedAtUnixMs; falls back to max transaction createdAtUnixMs.
 */
export function getEffectiveLastStatementImportMs(account: banking.IBankAccountProto): number {
    const explicitTs = toNumericInt64(account.lastStatementImportedAtUnixMs);
    if (explicitTs > 0) {
        return explicitTs;
    }

    let maxTxCreatedAt = 0;
    for (const tx of account.transactions || []) {
        const createdAt = toNumericInt64(tx.createdAtUnixMs);
        if (createdAt > maxTxCreatedAt) {
            maxTxCreatedAt = createdAt;
        }
    }
    return maxTxCreatedAt;
}

/**
 * Returns true if the account has never had a statement imported or its last import
 * occurred before the start of the current local calendar month.
 */
export function isStatementStale(lastImportMs: number, now: Date): boolean {
    if (lastImportMs <= 0) return true;
    const startOfCurrentMonthMs = new Date(now.getFullYear(), now.getMonth(), 1).getTime();
    return lastImportMs < startOfCurrentMonthMs;
}

/**
 * Formats a Unix ms timestamp as local YYYY-MM-DD.
 */
export function formatUnixMsDate(unixMs: number): string {
    return dateStringFromDateNumber(getDateNumber(new Date(unixMs)));
}

export class CompanySummaryPage extends PanelHandler {
    private companyManager: CompanyManager;
    private pageManager: PageManager;
    private nowProvider: () => Date;
    private panelElement: HTMLElement | null = null;
    private selectedPeriod: SummaryPnLPeriod = PERIOD_YTD;
    private loadedAccounting: LoadedAccountingData | null = null;

    constructor(
        companyManager: CompanyManager,
        pageManager: PageManager,
        nowProvider: () => Date = () => new Date()
    ) {
        super(PANEL_COMPANY_SUMMARY);
        this.companyManager = companyManager;
        this.pageManager = pageManager;
        this.nowProvider = nowProvider;
    }

    async init(): Promise<void> {
        await super.init();
        this.panelElement = document.getElementById(this.id);
    }

    async refresh(): Promise<void> {
        if (!this.panelElement) {
            this.panelElement = document.getElementById(this.id);
        }
        if (!this.panelElement) return;

        this.loadedAccounting = null;
        const companyId = this.companyManager.getCompanyId?.() ?? null;
        const pnlHref = escapeHtml(buildAppPath(PANEL_PNL, companyId));
        const inboxHref = escapeHtml(buildAppPath(PANEL_INBOX, companyId));
        const balanceSheetHref = escapeHtml(buildAppPath(PANEL_BALANCE_SHEET, companyId));
        const bankAccountsHref = escapeHtml(buildAppPath(PANEL_BANK_ACCOUNTS, companyId));

        this.panelElement.innerHTML = `
            <div class="panel-header-row">
                <div>
                    <h1 data-i18n="COMPANY_SUMMARY">${escapeHtml(I18n.t('COMPANY_SUMMARY'))}</h1>
                    <p class="panel-subtitle">${escapeHtml(I18n.t('SUMMARY_SUBTITLE'))}</p>
                </div>
            </div>

            <div class="summary-grid">
                <!-- Card 1: Summarized PnL -->
                <section class="summary-card" id="summary-pnl-card">
                    <div class="summary-card-header">
                        <h2 class="summary-card-title">${escapeHtml(I18n.t('SUMMARY_PNL_TITLE'))}</h2>
                        <a href="${pnlHref}" class="summary-card-link" ${DATA_TARGET_PANEL}="${PANEL_PNL}">
                            ${escapeHtml(I18n.t('SUMMARY_VIEW_FULL_PNL'))}
                        </a>
                    </div>
                    <div class="summary-pnl-controls">
                        <select id="${ID_PNL_PERIOD_SELECT}" class="summary-period-select" aria-label="${escapeHtml(I18n.t('PERIOD'))}">
                            <option value="${PERIOD_YTD}" ${this.selectedPeriod === PERIOD_YTD ? 'selected' : ''}>${escapeHtml(I18n.t('SUMMARY_PERIOD_YTD'))}</option>
                            <option value="${PERIOD_QUARTER}" ${this.selectedPeriod === PERIOD_QUARTER ? 'selected' : ''}>${escapeHtml(I18n.t('SUMMARY_PERIOD_THIS_QUARTER'))}</option>
                            <option value="${PERIOD_MONTH}" ${this.selectedPeriod === PERIOD_MONTH ? 'selected' : ''}>${escapeHtml(I18n.t('SUMMARY_PERIOD_THIS_MONTH'))}</option>
                        </select>
                        <p id="${ID_PNL_PERIOD_SUBTITLE}" class="summary-card-subtitle"></p>
                    </div>
                    <div id="${ID_PNL_CARD_BODY}" class="summary-card-body">
                        <div class="summary-loading">
                            <div class="spinner"></div>
                            <span>${escapeHtml(I18n.t('INITIALIZING'))}</span>
                        </div>
                    </div>
                </section>

                <!-- Card 2: Inbox Status -->
                <section class="summary-card" id="summary-inbox-card">
                    <div class="summary-card-header">
                        <h2 class="summary-card-title">${escapeHtml(I18n.t('SUMMARY_INBOX_TITLE'))}</h2>
                        <a href="${inboxHref}" class="summary-card-link" ${DATA_TARGET_PANEL}="${PANEL_INBOX}">
                            ${escapeHtml(I18n.t('SUMMARY_GO_TO_INBOX'))}
                        </a>
                    </div>
                    <div id="${ID_INBOX_CARD_BODY}" class="summary-card-body">
                        <div class="summary-loading">
                            <div class="spinner"></div>
                            <span>${escapeHtml(I18n.t('INITIALIZING'))}</span>
                        </div>
                    </div>
                </section>

                <!-- Card 3: Bank Account Balances -->
                <section class="summary-card" id="summary-bank-card">
                    <div class="summary-card-header">
                        <h2 class="summary-card-title">${escapeHtml(I18n.t('SUMMARY_BANK_BALANCES_TITLE'))}</h2>
                        <a href="${balanceSheetHref}" class="summary-card-link" ${DATA_TARGET_PANEL}="${PANEL_BALANCE_SHEET}">
                            ${escapeHtml(I18n.t('SUMMARY_VIEW_BALANCE_SHEET'))}
                        </a>
                    </div>
                    <div id="${ID_BANK_CARD_BODY}" class="summary-card-body">
                        <div class="summary-loading">
                            <div class="spinner"></div>
                            <span>${escapeHtml(I18n.t('INITIALIZING'))}</span>
                        </div>
                    </div>
                    <div class="summary-card-footer">
                        <a href="${bankAccountsHref}" class="summary-card-link summary-card-link-secondary" ${DATA_TARGET_PANEL}="${PANEL_BANK_ACCOUNTS}">
                            ${escapeHtml(I18n.t('SUMMARY_MANAGE_BANK_ACCOUNTS'))}
                        </a>
                    </div>
                </section>
            </div>
        `;

        this.bindNavigationLinks();

        // Always fetch fresh manager instances because CompanyManager.selectCompany resets them
        const accountingManager = this.companyManager.getAccountingManager();
        const bankingManager = this.companyManager.getBankingManager();
        const filesManager = this.companyManager.getFilesManager();

        const isCorporation =
            this.companyManager.getCompanyDetails?.()?.companyType ===
            companies.CompanyProtoRow.CompanyType.COMPANY_TYPE_INCORPORATED;

        const now = this.nowProvider();

        const [accountingResult, bankingResult, filesResult] = await Promise.allSettled([
            Promise.all([
                accountingManager.getAccounts(false),
                accountingManager.getTransactions(false),
                accountingManager.getInitialBalance(false),
            ]),
            bankingManager.getAccounts(false),
            filesManager.getUnassignedFiles(false),
        ]);

        if (accountingResult.status === 'fulfilled') {
            const [accounts, transactions, initialBalance] = accountingResult.value;
            this.loadedAccounting = {
                accounts: Array.isArray(accounts) ? accounts : [],
                transactions: Array.isArray(transactions) ? transactions : [],
                initialBalance: initialBalance ?? null,
            };
            this.renderPnLCard(now);
            this.bindPeriodSelector();
        } else {
            console.error('Summary: failed to load accounting data:', accountingResult.reason);
            this.renderCardError(ID_PNL_CARD_BODY);
        }

        const bankAccounts: banking.IBankAccountProto[] | null =
            bankingResult.status === 'fulfilled'
                ? (Array.isArray(bankingResult.value) ? bankingResult.value : [])
                : null;
        if (bankingResult.status === 'rejected') {
            console.error('Summary: failed to load banking data:', bankingResult.reason);
        }

        const unassignedFiles: files.IFileMetadataProto[] | null =
            filesResult.status === 'fulfilled'
                ? (Array.isArray(filesResult.value) ? filesResult.value : [])
                : null;
        if (filesResult.status === 'rejected') {
            console.error('Summary: failed to load inbox files:', filesResult.reason);
        }

        if (unassignedFiles !== null && bankAccounts !== null) {
            this.renderInboxCard(unassignedFiles, bankAccounts, isCorporation, now);
        } else {
            this.renderCardError(ID_INBOX_CARD_BODY);
        }

        if (this.loadedAccounting !== null && bankAccounts !== null) {
            this.renderBankBalancesCard(this.loadedAccounting, bankAccounts, isCorporation, now);
        } else {
            this.renderCardError(ID_BANK_CARD_BODY);
        }
    }

    private bindNavigationLinks(): void {
        if (!this.panelElement) return;
        const links = this.panelElement.querySelectorAll(`.summary-card-link[${DATA_TARGET_PANEL}]`);
        links.forEach(link => {
            link.addEventListener(HTTP_EVENT_CLICK, (event) => {
                event.preventDefault();
                const targetPanel = link.getAttribute(DATA_TARGET_PANEL);
                if (targetPanel) {
                    void this.pageManager.showPanel(targetPanel);
                }
            });
        });
    }

    private bindPeriodSelector(): void {
        const select = this.panelElement?.querySelector(`#${ID_PNL_PERIOD_SELECT}`) as HTMLSelectElement | null;
        if (!select) return;
        select.addEventListener('change', () => {
            const value = select.value;
            if (value === PERIOD_YTD || value === PERIOD_QUARTER || value === PERIOD_MONTH) {
                this.selectedPeriod = value;
                this.renderPnLCard(this.nowProvider());
            }
        });
    }

    private renderCardError(containerId: string): void {
        const container = this.panelElement?.querySelector(`#${containerId}`);
        if (!container) return;
        container.innerHTML = `<div class="summary-error status-error">${escapeHtml(I18n.t('SUMMARY_LOAD_ERROR'))}</div>`;
    }

    private renderYoYBadge(current: number, previous: number, invertColors: boolean): string {
        const pct = calculateYoYPercentChange(current, previous);
        if (pct === null) return '';

        const sign = pct > 0 ? '+' : '';
        let colorClass = 'summary-delta-neutral';
        if (pct > 0) {
            colorClass = invertColors ? 'summary-delta-negative' : 'summary-delta-positive';
        } else if (pct < 0) {
            colorClass = invertColors ? 'summary-delta-positive' : 'summary-delta-negative';
        }

        const tooltip = `${I18n.t('SUMMARY_PREVIOUS_YEAR')}: ${getCurrencyString(previous)}`;
        return `<span class="summary-delta-badge ${colorClass}" title="${escapeHtml(tooltip)}">${sign}${pct}%</span>`;
    }

    private renderPnLCard(now: Date): void {
        const body = this.panelElement?.querySelector(`#${ID_PNL_CARD_BODY}`);
        const subtitleEl = this.panelElement?.querySelector(`#${ID_PNL_PERIOD_SUBTITLE}`);
        if (!body || !this.loadedAccounting) return;

        const range = getPeriodDateRange(this.selectedPeriod, now);
        if (subtitleEl) {
            subtitleEl.textContent = `${dateStringFromDateNumber(range.startDateId)} – ${dateStringFromDateNumber(range.endDateId)}`;
        }

        const calculator = new AccountingCalculator(
            this.loadedAccounting.accounts,
            this.loadedAccounting.transactions,
            this.loadedAccounting.initialBalance
        );
        const pnl: PnLReport = calculator.calculatePnL(range.startDateId, range.endDateId);
        const prevPnl: PnLReport | null =
            this.selectedPeriod === PERIOD_YTD &&
            range.prevYearStartDateId != null &&
            range.prevYearEndDateId != null
                ? calculator.calculatePnL(range.prevYearStartDateId, range.prevYearEndDateId)
                : null;

        const currentEmpty =
            pnl.totalRevenues === 0 &&
            pnl.totalOperatingCosts === 0 &&
            pnl.totalFinancialItems === 0;
        const prevEmpty =
            !prevPnl ||
            (prevPnl.totalRevenues === 0 &&
                prevPnl.totalOperatingCosts === 0 &&
                prevPnl.totalFinancialItems === 0);

        if (currentEmpty && prevEmpty) {
            body.innerHTML = `<p class="summary-empty-text">${escapeHtml(I18n.t('SUMMARY_PNL_NO_DATA'))}</p>`;
            return;
        }

        const showFinancialItems =
            pnl.totalFinancialItems !== 0 || (prevPnl != null && prevPnl.totalFinancialItems !== 0);

        const yoyHintHtml =
            prevPnl != null
                ? `<p class="summary-yoy-hint">${escapeHtml(I18n.t('SUMMARY_YOY_LABEL'))} (${escapeHtml(dateStringFromDateNumber(range.prevYearStartDateId!))} – ${escapeHtml(dateStringFromDateNumber(range.prevYearEndDateId!))})</p>`
                : '';

        const revenuesBadge = prevPnl
            ? this.renderYoYBadge(pnl.totalRevenues, prevPnl.totalRevenues, false)
            : '';
        const costsBadge = prevPnl
            ? this.renderYoYBadge(pnl.totalOperatingCosts, prevPnl.totalOperatingCosts, true)
            : '';
        const netBadge = prevPnl
            ? this.renderYoYBadge(pnl.netResult, prevPnl.netResult, false)
            : '';

        const netResultClass = pnl.netResult >= 0 ? 'text-positive' : 'text-negative';

        body.innerHTML = `
            <div class="summary-metrics-list">
                <div class="summary-metric-row">
                    <span class="summary-metric-label">${escapeHtml(I18n.t('REVENUES'))}</span>
                    <div class="summary-metric-value-group">
                        ${revenuesBadge}
                        <span class="summary-metric-value">${escapeHtml(getCurrencyString(pnl.totalRevenues))}</span>
                    </div>
                </div>
                <div class="summary-metric-row">
                    <span class="summary-metric-label">${escapeHtml(I18n.t('OPERATING_COSTS'))}</span>
                    <div class="summary-metric-value-group">
                        ${costsBadge}
                        <span class="summary-metric-value">${escapeHtml(getCurrencyString(pnl.totalOperatingCosts))}</span>
                    </div>
                </div>
                ${showFinancialItems ? `
                <div class="summary-metric-row">
                    <span class="summary-metric-label">${escapeHtml(I18n.t('FINANCIAL_ITEMS'))}</span>
                    <div class="summary-metric-value-group">
                        <span class="summary-metric-value">${escapeHtml(getCurrencyString(pnl.totalFinancialItems))}</span>
                    </div>
                </div>` : ''}
                <div class="summary-metric-row summary-metric-row-highlight">
                    <span class="summary-metric-label">${escapeHtml(I18n.t('NET_RESULT'))}</span>
                    <div class="summary-metric-value-group">
                        ${netBadge}
                        <span class="summary-metric-value ${netResultClass}">${escapeHtml(getCurrencyString(pnl.netResult))}</span>
                    </div>
                </div>
            </div>
            ${yoyHintHtml}
        `;
    }

    private renderInboxCard(
        unassignedFiles: files.IFileMetadataProto[],
        bankAccounts: banking.IBankAccountProto[],
        isCorporation: boolean,
        now: Date
    ): void {
        const body = this.panelElement?.querySelector(`#${ID_INBOX_CARD_BODY}`);
        if (!body) return;

        const relevantBankAccounts = bankAccounts.filter(
            acc => isCorporation || acc.accountingAccountNumber !== SKATTEKONTO_ACCOUNT_NUMBER
        );

        const unassignedFilesCount = unassignedFiles.length;
        let unassociatedBankTxCount = 0;
        const staleAccounts: Array<{ account: banking.IBankAccountProto; lastImportMs: number }> = [];

        for (const acc of relevantBankAccounts) {
            for (const tx of acc.transactions || []) {
                if (!tx.transactionIds || tx.transactionIds.length === 0) {
                    unassociatedBankTxCount += 1;
                }
            }
            const lastImportMs = getEffectiveLastStatementImportMs(acc);
            if (isStatementStale(lastImportMs, now)) {
                staleAccounts.push({ account: acc, lastImportMs });
            }
        }

        const filesBadgeClass = unassignedFilesCount > 0 ? 'summary-count-badge warning' : 'summary-count-badge neutral';
        const bankTxBadgeClass = unassociatedBankTxCount > 0 ? 'summary-count-badge warning' : 'summary-count-badge neutral';

        let statementsSectionHtml = '';
        if (relevantBankAccounts.length > 0) {
            if (staleAccounts.length > 0) {
                const staleLabel = I18n.t('SUMMARY_STATEMENTS_OUTDATED').replace('{count}', String(staleAccounts.length));
                const staleItemsHtml = staleAccounts
                    .map(({ account, lastImportMs }) => {
                        const accountTitle = account.accountName || account.bankName || String(account.accountingAccountNumber || '');
                        const dateLabel =
                            lastImportMs > 0
                                ? I18n.t('SUMMARY_STATEMENT_LAST_IMPORTED').replace('{date}', formatUnixMsDate(lastImportMs))
                                : I18n.t('SUMMARY_STATEMENT_NEVER_IMPORTED');
                        return `
                            <li class="summary-stale-account-item">
                                <span class="summary-stale-account-name">${escapeHtml(accountTitle)}</span>
                                <span class="summary-stale-account-date text-negative">${escapeHtml(dateLabel)}</span>
                            </li>
                        `;
                    })
                    .join('');

                statementsSectionHtml = `
                    <div class="summary-statements-block">
                        <div class="summary-metric-row">
                            <span class="summary-metric-label">${escapeHtml(I18n.t('SUMMARY_STATEMENTS_STATUS_LABEL'))}</span>
                            <span class="summary-status-badge danger">${escapeHtml(staleLabel)}</span>
                        </div>
                        <ul class="summary-stale-accounts-list">
                            ${staleItemsHtml}
                        </ul>
                    </div>
                `;
            } else {
                statementsSectionHtml = `
                    <div class="summary-metric-row">
                        <span class="summary-metric-label">${escapeHtml(I18n.t('SUMMARY_STATEMENTS_STATUS_LABEL'))}</span>
                        <span class="summary-status-badge ok">${escapeHtml(I18n.t('SUMMARY_STATEMENTS_UP_TO_DATE'))}</span>
                    </div>
                `;
            }
        }

        const allCaughtUp =
            unassignedFilesCount === 0 &&
            unassociatedBankTxCount === 0 &&
            staleAccounts.length === 0;

        body.innerHTML = `
            <div class="summary-metrics-list">
                <div class="summary-metric-row">
                    <span class="summary-metric-label">${escapeHtml(I18n.t('SUMMARY_INBOX_FILES_LABEL'))}</span>
                    <span class="${filesBadgeClass}">${unassignedFilesCount}</span>
                </div>
                <div class="summary-metric-row">
                    <span class="summary-metric-label">${escapeHtml(I18n.t('SUMMARY_INBOX_BANK_TX_LABEL'))}</span>
                    <span class="${bankTxBadgeClass}">${unassociatedBankTxCount}</span>
                </div>
                ${statementsSectionHtml}
            </div>
            ${allCaughtUp ? `<div class="summary-all-caught-up">${escapeHtml(I18n.t('SUMMARY_INBOX_ALL_CAUGHT_UP'))}</div>` : ''}
        `;
    }

    private formatStatementDateMeta(lastImportMs: number, now: Date): string {
        const stale = isStatementStale(lastImportMs, now);
        const text =
            lastImportMs > 0
                ? I18n.t('SUMMARY_STATEMENT_LAST_IMPORTED').replace('{date}', formatUnixMsDate(lastImportMs))
                : I18n.t('SUMMARY_STATEMENT_NEVER_IMPORTED');
        const cls = stale ? 'summary-account-statement-date text-negative' : 'summary-account-statement-date';
        return `<span class="${cls}">${escapeHtml(text)}</span>`;
    }

    private renderBankBalancesCard(
        loadedAccounting: LoadedAccountingData,
        bankAccounts: banking.IBankAccountProto[],
        isCorporation: boolean,
        now: Date
    ): void {
        const body = this.panelElement?.querySelector(`#${ID_BANK_CARD_BODY}`);
        if (!body) return;

        const todayDateId = getDateNumber(now);
        const calculator = new AccountingCalculator(
            loadedAccounting.accounts,
            loadedAccounting.transactions,
            loadedAccounting.initialBalance
        );

        const subtitleHtml = `<p class="summary-card-subtitle">${escapeHtml(
            I18n.t('SUMMARY_LEDGER_BALANCE_NOTE').replace('{date}', dateStringFromDateNumber(todayDateId))
        )}</p>`;

        const configuredRegularAccounts = bankAccounts
            .filter(a => a.accountingAccountNumber && a.accountingAccountNumber !== SKATTEKONTO_ACCOUNT_NUMBER)
            .sort((a, b) => {
                const numDiff = (a.accountingAccountNumber || 0) - (b.accountingAccountNumber || 0);
                if (numDiff !== 0) return numDiff;
                return (a.accountName || '').localeCompare(b.accountName || '');
            });

        let accountsRowsHtml = '';
        let totalBankBalance = 0;
        let hasBankRows = false;

        if (configuredRegularAccounts.length > 0) {
            hasBankRows = true;
            accountsRowsHtml = configuredRegularAccounts
                .map(acc => {
                    const accNum = acc.accountingAccountNumber!;
                    const balance = calculator.getAccountBalance(accNum, todayDateId);
                    totalBankBalance += balance;

                    const title = acc.accountName || acc.bankName || `${accNum}`;
                    const metaParts: string[] = [];
                    if (acc.bankName && acc.bankName !== title) {
                        metaParts.push(escapeHtml(acc.bankName));
                    }
                    metaParts.push(escapeHtml(String(accNum)));
                    const lastImportMs = getEffectiveLastStatementImportMs(acc);

                    return `
                        <div class="summary-bank-row">
                            <div class="summary-bank-info">
                                <span class="summary-bank-name">${escapeHtml(title)}</span>
                                <span class="summary-bank-meta">
                                    ${metaParts.join(' · ')} · ${this.formatStatementDateMeta(lastImportMs, now)}
                                </span>
                            </div>
                            <span class="summary-bank-amount">${escapeHtml(getCurrencyString(balance))}</span>
                        </div>
                    `;
                })
                .join('');
        } else {
            // Fall back to non-zero 1900..1999 ledger accounts when no BankAccountProto is configured
            const fallbackLedgerAccounts = loadedAccounting.accounts
                .filter(acc => acc.number != null && acc.number >= BANK_CLASS_MIN && acc.number <= BANK_CLASS_MAX)
                .sort((a, b) => (a.number || 0) - (b.number || 0))
                .map(acc => ({
                    accountNumber: acc.number!,
                    name: acc.name || `${acc.number}`,
                    balance: calculator.getAccountBalance(acc.number!, todayDateId),
                }))
                .filter(row => row.balance !== 0);

            if (fallbackLedgerAccounts.length > 0) {
                hasBankRows = true;
                accountsRowsHtml = fallbackLedgerAccounts
                    .map(row => {
                        totalBankBalance += row.balance;
                        return `
                            <div class="summary-bank-row">
                                <div class="summary-bank-info">
                                    <span class="summary-bank-name">${escapeHtml(row.name)}</span>
                                    <span class="summary-bank-meta">${escapeHtml(String(row.accountNumber))}</span>
                                </div>
                                <span class="summary-bank-amount">${escapeHtml(getCurrencyString(row.balance))}</span>
                            </div>
                        `;
                    })
                    .join('');
            }
        }

        const bankSectionHtml = hasBankRows
            ? `
                <div class="summary-bank-list">
                    ${accountsRowsHtml}
                </div>
                <div class="summary-metric-row summary-metric-row-highlight">
                    <span class="summary-metric-label">${escapeHtml(I18n.t('SUMMARY_TOTAL_BANK_BALANCE'))}</span>
                    <span class="summary-metric-value">${escapeHtml(getCurrencyString(totalBankBalance))}</span>
                </div>
            `
            : `<p class="summary-empty-text">${escapeHtml(I18n.t('SUMMARY_NO_BANK_ACCOUNTS'))}</p>`;

        // Skattekonto (1630) is shown for corporations only
        let skattekontoSectionHtml = '';
        if (isCorporation) {
            const skattekontoBankAcc = bankAccounts.find(
                a => a.accountingAccountNumber === SKATTEKONTO_ACCOUNT_NUMBER
            );
            const acc1630 = loadedAccounting.accounts.find(
                a => a.number === SKATTEKONTO_ACCOUNT_NUMBER && !a.disabled
            );
            if (skattekontoBankAcc || acc1630) {
                const skatteBalance = calculator.getAccountBalance(SKATTEKONTO_ACCOUNT_NUMBER, todayDateId);
                const skatteTitle = skattekontoBankAcc?.accountName || I18n.t('SUMMARY_SKATTEKONTO_LABEL');
                const metaHtml = skattekontoBankAcc
                    ? `${escapeHtml(String(SKATTEKONTO_ACCOUNT_NUMBER))} · ${this.formatStatementDateMeta(
                          getEffectiveLastStatementImportMs(skattekontoBankAcc),
                          now
                      )}`
                    : escapeHtml(String(SKATTEKONTO_ACCOUNT_NUMBER));

                skattekontoSectionHtml = `
                    <div class="summary-skattekonto-section">
                        <div class="summary-bank-row">
                            <div class="summary-bank-info">
                                <span class="summary-bank-name">${escapeHtml(skatteTitle)}</span>
                                <span class="summary-bank-meta">${metaHtml}</span>
                            </div>
                            <span class="summary-bank-amount">${escapeHtml(getCurrencyString(skatteBalance))}</span>
                        </div>
                    </div>
                `;
            }
        }

        body.innerHTML = `
            ${subtitleHtml}
            ${bankSectionHtml}
            ${skattekontoSectionHtml}
        `;
    }
}
