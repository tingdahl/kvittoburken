import { PanelHandler } from "@tingdahl/tsutils/ui";
import { I18n } from "../../core/i18n.js";
import { AccountingManager } from "./accounting_manager.js";
import { dateStringFromDateNumber, getYearFromDateNumber } from "../../core/utils.js";
import { HTTP_EVENT_CLICK } from "../../core/common.js";
import { SieHandler } from "./sie.js";
import { ImportSieModal } from "./import_sie_modal.js";
import { isReadOnlyMode, applyReadOnlyControlState } from "../../core/read_only.js";

export class AccountingSettingsPage extends PanelHandler {
    private dateInputId = 'locked-until-date-input';
    private accrualRadioId = 'accounting-method-accrual';
    private cashRadioId = 'accounting-method-cash';
    private saveBtnId = 'save-accounting-settings-button';
    private clearBtnId = 'clear-locked-until-button';
    private statusId = 'accounting-settings-status';
    private sieYearSelectId = 'accounting-settings-sie-year-select';
    private exportSieBtnId = 'export-sie-button';
    private importSieBtnId = 'import-sie-button';
    private accountingManager: AccountingManager;

    constructor(accountingManager: AccountingManager) {
        super('accounting-settings-panel');
        this.accountingManager = accountingManager;
    }

    async init(): Promise<void> {
        await super.init();
        const saveBtn = document.getElementById(this.saveBtnId) as HTMLButtonElement;
        const clearBtn = document.getElementById(this.clearBtnId) as HTMLButtonElement;
        const exportSieBtn = document.getElementById(this.exportSieBtnId) as HTMLButtonElement | null;
        const importSieBtn = document.getElementById(this.importSieBtnId) as HTMLButtonElement | null;

        if (saveBtn) {
            saveBtn.addEventListener(HTTP_EVENT_CLICK, () => this.saveSettingsClicked());
        }
        if (clearBtn) {
            clearBtn.addEventListener(HTTP_EVENT_CLICK, () => this.clearDateClicked());
        }
        if (exportSieBtn) {
            exportSieBtn.addEventListener(HTTP_EVENT_CLICK, () => this.exportSieClicked());
        }
        if (importSieBtn) {
            importSieBtn.addEventListener(HTTP_EVENT_CLICK, () => this.importSieClicked());
        }
    }

    async exportSieClicked(): Promise<void> {
        try {
            const accountingData = await this.accountingManager.getAccounting(false);
            const companyDetails = this.accountingManager.companyManager.getCompanyDetails();
            const yearSelect = document.getElementById(this.sieYearSelectId) as HTMLSelectElement | null;
            const selectedYear = Number.parseInt(yearSelect?.value || '0', 10);
            SieHandler.exportAndDownload(accountingData, companyDetails, isNaN(selectedYear) ? 0 : selectedYear);
        } catch (err) {
            console.error("Failed to export SIE4:", err);
        }
    }

    private isReadOnly(): boolean {
        return isReadOnlyMode(this.accountingManager.companyManager?.getCompanyId?.() ?? undefined);
    }

    private applyReadOnlyState(): void {
        const panel = document.getElementById(this.id);
        if (panel) {
            applyReadOnlyControlState(panel, this.isReadOnly());
        }
    }

    importSieClicked(): void {
        if (this.isReadOnly()) return;
        ImportSieModal.open(this.accountingManager, async () => {
            await this.refresh();
        });
    }

    clearDateClicked(): void {
        if (this.isReadOnly()) return;
        const dateInput = document.getElementById(this.dateInputId) as HTMLInputElement;
        if (dateInput) {
            dateInput.value = '';
        }
        const statusEl = document.getElementById(this.statusId) as HTMLParagraphElement;
        if (statusEl) {
            statusEl.textContent = '';
            statusEl.className = 'settings-status';
        }
    }

    async saveSettingsClicked(): Promise<void> {
        if (this.isReadOnly()) return;
        const dateInput = document.getElementById(this.dateInputId) as HTMLInputElement;
        const cashRadio = document.getElementById(this.cashRadioId) as HTMLInputElement;
        const statusEl = document.getElementById(this.statusId) as HTMLParagraphElement;

        if (statusEl) {
            statusEl.textContent = '';
            statusEl.className = 'settings-status';
        }

        let dateId = 0;
        if (dateInput && dateInput.value) {
            const parts = dateInput.value.split('-').map(Number);
            if (parts.length === 3 && !isNaN(parts[0]) && !isNaN(parts[1]) && !isNaN(parts[2])) {
                dateId = parts[0] * 10000 + parts[1] * 100 + parts[2];
            }
        }

        const isCashBasis = cashRadio ? cashRadio.checked : false;

        try {
            await this.accountingManager.saveSettings({
                lockedUntilDateId: dateId,
                cashBasisAccounting: isCashBasis
            });

            if (statusEl) {
                statusEl.textContent = I18n.t('SAVE_SUCCESS');
                statusEl.className = 'settings-status status-success';
            }
        } catch (error: any) {
            console.error("Error saving accounting settings:", error);
            if (statusEl) {
                statusEl.textContent = error.message || I18n.t('ERROR_SAVE_FAILED');
                statusEl.className = 'settings-status status-error';
            }
        }
    }

    async refresh(): Promise<void> {
        const dateInput = document.getElementById(this.dateInputId) as HTMLInputElement;
        const accrualRadio = document.getElementById(this.accrualRadioId) as HTMLInputElement;
        const cashRadio = document.getElementById(this.cashRadioId) as HTMLInputElement;
        const statusEl = document.getElementById(this.statusId) as HTMLParagraphElement;

        if (statusEl) {
            statusEl.textContent = '';
            statusEl.className = 'settings-status';
        }

        try {
            const settings = await this.accountingManager.getSettings();
            if (dateInput) {
                if (settings?.lockedUntilDateId && settings.lockedUntilDateId > 0) {
                    dateInput.value = dateStringFromDateNumber(settings.lockedUntilDateId);
                } else {
                    dateInput.value = '';
                }
            }
            if (settings?.cashBasisAccounting) {
                if (cashRadio) cashRadio.checked = true;
            } else {
                if (accrualRadio) accrualRadio.checked = true;
            }

            await this.populateSieYearSelect();
        } catch (error) {
            console.error("Error loading accounting settings:", error);
        }
        this.applyReadOnlyState();
    }

    private async populateSieYearSelect(): Promise<void> {
        const yearSelect = document.getElementById(this.sieYearSelectId) as HTMLSelectElement | null;
        if (!yearSelect) return;

        const previousVal = yearSelect.value;
        const transactions = await this.accountingManager.getTransactions(false);
        const years = new Set<number>();
        for (const tx of transactions) {
            const y = getYearFromDateNumber(tx.dateId ?? 0);
            if (y > 1900 && y < 2100) {
                years.add(y);
            }
        }
        const sortedYears = Array.from(years).sort((a, b) => b - a);

        yearSelect.innerHTML = '';
        const allOpt = document.createElement('option');
        allOpt.value = '0';
        allOpt.textContent = I18n.t('ALL_YEARS') || 'Alla år';
        yearSelect.appendChild(allOpt);

        for (const y of sortedYears) {
            const opt = document.createElement('option');
            opt.value = String(y);
            opt.textContent = String(y);
            yearSelect.appendChild(opt);
        }

        if (previousVal && Array.from(yearSelect.options).some(o => o.value === previousVal)) {
            yearSelect.value = previousVal;
        } else if (sortedYears.length > 0) {
            yearSelect.value = String(sortedYears[0]);
        }
    }
}
