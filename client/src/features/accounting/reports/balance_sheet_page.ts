import { PanelHandler } from "@tingdahl/tsutils/ui";
import { I18n } from "../../../core/i18n.js";
import { AccountingManager } from "../accounting_manager.js";
import { AccountingCalculator, BalanceSheetReport, AccountClassReport, AccountGroupReport } from "./accounting_calculator.js";
import { getCurrencyString, getYearFromDateNumber, getDateNumber, dateStringFromDateNumber, escapeHtml } from "../../../core/utils.js";
import { accounting } from "../../../proto/compiled_proto.js";
import { HTTP_EVENT_CLICK } from "../../../core/common.js";

export class BalanceSheetPage extends PanelHandler {
    private accountingManager: AccountingManager;
    private panelElement: HTMLElement | null = null;
    private selectedYear: number = 0;
    private expandedItems: Set<string> = new Set(); // Stores expanded class/group keys e.g. "c-1", "g-19"

    constructor(accountingManager: AccountingManager) {
        super('balance-sheet-panel');
        this.accountingManager = accountingManager;
        this.selectedYear = new Date().getFullYear();
    }

    async init(): Promise<void> {
        await super.init();
        this.panelElement = document.getElementById(this.id);
    }

    async refresh(): Promise<void> {
        if (!this.panelElement) return;

        this.panelElement.innerHTML = `
            <div class="panel-header-row">
                <div>
                    <h1 data-i18n="BALANCE_SHEET">${I18n.t('BALANCE_SHEET')}</h1>
                    <p id="bs-date-subtitle" class="panel-subtitle"></p>
                </div>
            </div>
            <div class="transactions-controls report-controls">
                <select id="bs-year-select" class="report-year-select"></select>
                <button type="button" id="bs-toggle-expand-all" class="btn btn-secondary btn-sm">
                    ${I18n.t('EXPAND_ALL')}
                </button>
            </div>

            <div id="bs-report-body" class="report-body-container">
                <div class="inbox-loading-state">
                    <div class="spinner"></div>
                    <p>${I18n.t('INITIALIZING')}</p>
                </div>
            </div>
        `;

        await this.loadAndRender();
    }

    private async loadAndRender(): Promise<void> {
        const reportBody = this.panelElement?.querySelector('#bs-report-body') as HTMLElement | null;
        const yearSelect = this.panelElement?.querySelector('#bs-year-select') as HTMLSelectElement | null;
        const subtitleEl = this.panelElement?.querySelector('#bs-date-subtitle');
        const toggleAllBtn = this.panelElement?.querySelector('#bs-toggle-expand-all') as HTMLButtonElement | null;

        if (!reportBody || !yearSelect) return;

        try {
            const [accounts, transactions, initialBalance] = await Promise.all([
                this.accountingManager.getAccounts(false),
                this.accountingManager.getTransactions(false),
                this.accountingManager.getInitialBalance(false)
            ]);

            // Populate years dropdown
            this.populateYearDropdown(yearSelect, transactions);

            // Bind year change before any early return so empty-year views remain switchable
            yearSelect.onchange = () => {
                this.selectedYear = Number.parseInt(yearSelect.value);
                this.loadAndRender();
            };

            const year = Number.parseInt(yearSelect.value);
            const currentYear = new Date().getFullYear();

            // Calculate As-Of Date
            let asOfDateId: number;
            if (year === currentYear) {
                asOfDateId = getDateNumber(new Date());
            } else {
                asOfDateId = year * 10000 + 1231; // YYYY-12-31
            }

            if (subtitleEl) {
                subtitleEl.textContent = `${I18n.t('AS_OF_DATE')} ${dateStringFromDateNumber(asOfDateId)}`;
            }

            const calculator = new AccountingCalculator(accounts, transactions, initialBalance);
            const bs = calculator.calculateBalanceSheet(asOfDateId);

            if (bs.totalAssets === 0 && bs.totalEquityAndLiabilities === 0 && bs.assets.length === 0 && bs.equityAndLiabilities.length === 0) {
                if (toggleAllBtn) {
                    toggleAllBtn.onclick = null;
                }
                reportBody.innerHTML = `
                    <div class="inbox-empty-state">
                        <span class="inbox-empty-icon">📊</span>
                        <h3>${I18n.t('NO_REPORT_DATA')}</h3>
                    </div>
                `;
                return;
            }

            reportBody.innerHTML = `
                <div class="financial-report-card">
                    <!-- Assets Section -->
                    <div class="report-section">
                        <div class="report-section-header">
                            <h2>${I18n.t('ASSETS')}</h2>
                        </div>
                        <div class="report-tree-table">
                            ${this.renderClassesTree(bs.assets, 'asset')}
                            <div class="report-summary-row grand-total">
                                <span class="summary-label">${I18n.t('TOTAL_ASSETS')}</span>
                                <span class="summary-value">${getCurrencyString(bs.totalAssets)}</span>
                            </div>
                        </div>
                    </div>

                    <!-- Equity and Liabilities Section -->
                    <div class="report-section mt-8">
                        <div class="report-section-header">
                            <h2>${I18n.t('EQUITY_AND_LIABILITIES')}</h2>
                        </div>
                        <div class="report-tree-table">
                            ${this.renderClassesTree(bs.equityAndLiabilities, 'equity_liability')}
                            <div class="report-summary-row grand-total">
                                <span class="summary-label">${I18n.t('TOTAL_EQUITY_AND_LIABILITIES')}</span>
                                <span class="summary-value">${getCurrencyString(bs.totalEquityAndLiabilities)}</span>
                            </div>
                        </div>
                    </div>
                </div>
            `;

            // Bind click events on expandable rows
            this.bindTreeInteractions(reportBody);

            // Bind expand/collapse all
            if (toggleAllBtn) {
                toggleAllBtn.onclick = () => {
                    const allKeys = this.getAllKeys(bs);
                    const isAllExpanded = allKeys.every(k => this.expandedItems.has(k));
                    if (isAllExpanded) {
                        this.expandedItems.clear();
                        toggleAllBtn.textContent = I18n.t('EXPAND_ALL');
                    } else {
                        allKeys.forEach(k => this.expandedItems.add(k));
                        toggleAllBtn.textContent = I18n.t('COLLAPSE_ALL');
                    }
                    this.loadAndRender();
                };
            }

        } catch (err: any) {
            console.error("Failed to render Balance Sheet:", err);
            const msg = escapeHtml(err?.message || I18n.t('FAILED_TO_CONNECT'));
            reportBody.innerHTML = `<div class="status-error"><p>${msg}</p></div>`;
        }
    }

    private populateYearDropdown(yearSelect: HTMLSelectElement, transactions: accounting.ITransactionRowProto[]): void {
        const yearsSet = new Set<number>();
        yearsSet.add(new Date().getFullYear());
        for (const tx of transactions) {
            const yr = getYearFromDateNumber(tx.dateId ?? 0);
            if (yr > 0) yearsSet.add(yr);
        }

        const sortedYears = Array.from(yearsSet).sort((a, b) => b - a);
        yearSelect.innerHTML = '';

        for (const yr of sortedYears) {
            const option = document.createElement('option');
            option.value = yr.toString();
            option.textContent = yr.toString();
            yearSelect.appendChild(option);
        }

        if (sortedYears.includes(this.selectedYear)) {
            yearSelect.value = this.selectedYear.toString();
        } else {
            yearSelect.value = sortedYears[0].toString();
            this.selectedYear = sortedYears[0];
        }
    }

    private getAllKeys(bs: BalanceSheetReport): string[] {
        const keys: string[] = [];
        const process = (classes: AccountClassReport[]) => {
            for (const c of classes) {
                keys.push(`c-${c.code}`);
                for (const g of c.groups) {
                    keys.push(`g-${g.code}`);
                }
            }
        };
        process(bs.assets);
        process(bs.equityAndLiabilities);
        return keys;
    }

    private renderClassesTree(classes: AccountClassReport[], sectionType: string): string {
        return classes.map(c => {
            const classKey = `c-${c.code}`;
            const isClassExpanded = this.expandedItems.has(classKey);

            const groupsHtml = isClassExpanded ? c.groups.map(g => {
                const groupKey = `g-${g.code}`;
                const isGroupExpanded = this.expandedItems.has(groupKey);

                const accountsHtml = isGroupExpanded ? g.accounts.map(acc => `
                    <div class="report-tree-row account-row">
                        <span class="report-col-code">${acc.accountNumber}</span>
                        <span class="report-col-name">${acc.accountName}</span>
                        <span class="report-col-amount">${getCurrencyString(acc.amount)}</span>
                    </div>
                `).join('') : '';

                return `
                    <div class="report-tree-group-container">
                        <div class="report-tree-row group-row" data-tree-key="${groupKey}">
                            <span class="report-tree-toggle">${isGroupExpanded ? '▼' : '▶'}</span>
                            <span class="report-col-code">${g.rangeStr || g.code}</span>
                            <span class="report-col-name">${g.name}</span>
                            <span class="report-col-amount">${getCurrencyString(g.total)}</span>
                        </div>
                        ${accountsHtml}
                    </div>
                `;
            }).join('') : '';

            return `
                <div class="report-tree-class-container">
                    <div class="report-tree-row class-row" data-tree-key="${classKey}">
                        <span class="report-tree-toggle">${isClassExpanded ? '▼' : '▶'}</span>
                        <span class="report-col-code">${c.rangeStr || c.code}</span>
                        <span class="report-col-name">${c.name}</span>
                        <span class="report-col-amount">${getCurrencyString(c.total)}</span>
                    </div>
                    ${groupsHtml}
                </div>
            `;
        }).join('');
    }

    private bindTreeInteractions(container: HTMLElement): void {
        const rows = container.querySelectorAll('.report-tree-row[data-tree-key]');
        rows.forEach(row => {
            row.addEventListener(HTTP_EVENT_CLICK, (e) => {
                e.stopPropagation();
                const key = row.getAttribute('data-tree-key');
                if (!key) return;

                if (this.expandedItems.has(key)) {
                    this.expandedItems.delete(key);
                } else {
                    this.expandedItems.add(key);
                }
                this.loadAndRender();
            });
        });
    }
}
