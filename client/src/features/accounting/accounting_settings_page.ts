import { PanelHandler } from "../../core/pagemanager.js";
import { I18n } from "../../core/i18n.js";
import { AccountingManager } from "./accounting_manager.js";
import { dateStringFromDateNumber } from "../../core/utils.js";
import { HTTP_EVENT_CLICK } from "../../core/common.js";

export class AccountingSettingsPage extends PanelHandler {
    private dateInputId = 'locked-until-date-input';
    private accrualRadioId = 'accounting-method-accrual';
    private cashRadioId = 'accounting-method-cash';
    private saveBtnId = 'save-accounting-settings-button';
    private clearBtnId = 'clear-locked-until-button';
    private statusId = 'accounting-settings-status';
    private accountingManager: AccountingManager;

    constructor(accountingManager: AccountingManager) {
        super('accounting-settings-panel');
        this.accountingManager = accountingManager;
    }

    async init(): Promise<void> {
        await super.init();
        const saveBtn = document.getElementById(this.saveBtnId) as HTMLButtonElement;
        const clearBtn = document.getElementById(this.clearBtnId) as HTMLButtonElement;

        if (saveBtn) {
            saveBtn.addEventListener(HTTP_EVENT_CLICK, () => this.saveSettingsClicked());
        }
        if (clearBtn) {
            clearBtn.addEventListener(HTTP_EVENT_CLICK, () => this.clearDateClicked());
        }
    }

    clearDateClicked(): void {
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
        } catch (error) {
            console.error("Error loading accounting settings:", error);
        }
    }
}
