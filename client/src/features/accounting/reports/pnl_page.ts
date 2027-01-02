import { PanelHandler } from "@tingdahl/tsutils/ui";
import { I18n } from "../../../core/i18n.js";
import { AccountingManager } from "../accounting_manager.js";
import { AccountingCalculator, PnLReport, AccountClassReport, AccountGroupReport } from "./accounting_calculator.js";
import { getCurrencyString, getYearFromDateNumber, getDateNumber, dateStringFromDateNumber, escapeHtml } from "../../../core/utils.js";
import { accounting } from "../../../proto/compiled_proto.js";
import { HTTP_EVENT_CLICK } from "../../../core/common.js";

export class PnLPage extends PanelHandler {
    private accountingManager: AccountingManager;
    private panelElement: HTMLElement | null = null;
    private selectedYear: number = 0;
    private expandedItems: Set<string> = new Set(); // Stores expanded class/group keys e.g. "c-3", "g-30"

    constructor(accountingManager: AccountingManager) {
        super('pnl-sheet-panel');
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
                    <h1 data-i18n="PNL_SHEET">${I18n.t('PNL_SHEET')}</h1>
                    <p id="pnl-date-subtitle" class="panel-subtitle"></p>
                </div>
            </div>
            <div class="transactions-controls report-controls">
                <select id="pnl-year-select" class="report-year-select"></select>
                <button type="button" id="pnl-toggle-expand-all" class="btn btn-secondary btn-sm">
                    ${I18n.t('EXPAND_ALL')}
                </button>
            </div>

            <div id="pnl-report-body" class="report-body-container">
                <div class="inbox-loading-state">
                    <div class="spinner"></div>
                    <p>${I18n.t('INITIALIZING')}</p>
                </div>
            </div>
        `;

        await this.loadAndRender();
    }

    private async loadAndRender(): Promise<void> {
        const reportBody = this.panelElement?.querySelector('#pnl-report-body') as HTMLElement | null;
        const yearSelect = this.panelElement?.querySelector('#pnl-year-select') as HTMLSelectElement | null;
        const subtitleEl = this.panelElement?.querySelector('#pnl-date-subtitle');
        const toggleAllBtn = this.panelElement?.querySelector('#pnl-toggle-expand-all') as HTMLButtonElement | null;

        if (!reportBody || !yearSelect) return;

        try {
            const [accounts, transactions] = await Promise.all([
                this.accountingManager.getAccounts(false),
                this.accountingManager.getTransactions(false)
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

            // Calculate Period Dates
            const startDateId = year * 10000 + 101; // YYYY-01-01
            let endDateId: number;
            if (year === currentYear) {
                endDateId = getDateNumber(new Date());
            } else {
                endDateId = year * 10000 + 1231; // YYYY-12-31
            }

            if (subtitleEl) {
                subtitleEl.textContent = `${I18n.t('PERIOD')}: ${dateStringFromDateNumber(startDateId)} – ${dateStringFromDateNumber(endDateId)}`;
            }

            const calculator = new AccountingCalculator(accounts, transactions, null);
            const pnl = calculator.calculatePnL(startDateId, endDateId);

            if (pnl.totalRevenues === 0 && pnl.totalOperatingCosts === 0 && pnl.totalFinancialItems === 0) {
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
                    <!-- Revenues Section -->
                    <div class="report-section">
                        <div class="report-section-header">
                            <h2>${I18n.t('REVENUES')}</h2>
                        </div>
                        <div class="report-tree-table">
                            ${this.renderClassesTree(pnl.revenues)}
                            <div class="report-summary-row subtotal">
                                <span class="summary-label">${I18n.t('TOTAL_REVENUES')}</span>
                                <span class="summary-value">${getCurrencyString(pnl.totalRevenues)}</span>
                            </div>
                        </div>
                    </div>

                    <!-- Operating Costs Section -->
                    <div class="report-section mt-8">
                        <div class="report-section-header">
                            <h2>${I18n.t('OPERATING_COSTS')}</h2>
                        </div>
                        <div class="report-tree-table">
                            ${this.renderClassesTree(pnl.operatingCosts)}
                            <div class="report-summary-row subtotal">
                                <span class="summary-label">${I18n.t('TOTAL_OPERATING_COSTS')}</span>
                                <span class="summary-value">${getCurrencyString(pnl.totalOperatingCosts)}</span>
                            </div>
                        </div>
                    </div>

                    <!-- Operating Result Subtotal -->
                    <div class="report-highlight-row">
                        <span class="highlight-label">${I18n.t('OPERATING_RESULT')}</span>
                        <span class="highlight-value ${pnl.operatingResult >= 0 ? 'text-positive' : 'text-negative'}">${getCurrencyString(pnl.operatingResult)}</span>
                    </div>

                    <!-- Financial Items Section -->
                    ${pnl.financialItems.length > 0 ? `
                        <div class="report-section mt-8">
                            <div class="report-section-header">
                                <h2>${I18n.t('FINANCIAL_ITEMS')}</h2>
                            </div>
                            <div class="report-tree-table">
                                ${this.renderClassesTree(pnl.financialItems)}
                                <div class="report-summary-row subtotal">
                                    <span class="summary-label">${I18n.t('TOTAL_FINANCIAL_ITEMS')}</span>
                                    <span class="summary-value">${getCurrencyString(pnl.totalFinancialItems)}</span>
                                </div>
                            </div>
                        </div>

                        <!-- Result After Financial Items -->
                        <div class="report-highlight-row">
                            <span class="highlight-label">${I18n.t('RESULT_AFTER_FINANCIAL_ITEMS')}</span>
                            <span class="highlight-value ${pnl.resultAfterFinancialItems >= 0 ? 'text-positive' : 'text-negative'}">${getCurrencyString(pnl.resultAfterFinancialItems)}</span>
                        </div>
                    ` : ''}

                    <!-- Final Net Result -->
                    <div class="report-grand-total-row">
                        <span class="grand-total-label">${I18n.t('NET_RESULT')}</span>
                        <span class="grand-total-value ${pnl.netResult >= 0 ? 'text-positive' : 'text-negative'}">${getCurrencyString(pnl.netResult)}</span>
                    </div>
                </div>
            `;

            // Bind click events on expandable rows
            this.bindTreeInteractions(reportBody);

            // Bind expand/collapse all
            if (toggleAllBtn) {
                toggleAllBtn.onclick = () => {
                    const allKeys = this.getAllKeys(pnl);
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
            console.error("Failed to render PnL Sheet:", err);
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

    private getAllKeys(pnl: PnLReport): string[] {
        const keys: string[] = [];
        const process = (classes: AccountClassReport[]) => {
            for (const c of classes) {
                keys.push(`c-${c.code}`);
                for (const g of c.groups) {
                    keys.push(`g-${g.code}`);
                }
            }
        };
        process(pnl.revenues);
        process(pnl.operatingCosts);
        process(pnl.financialItems);
        return keys;
    }

    private renderClassesTree(classes: AccountClassReport[]): string {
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
