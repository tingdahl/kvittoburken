import { PanelHandler } from "../../core/pagemanager.js";
import { I18n } from "../../core/i18n.js";
import { CompanyManager } from "./company_manager.js";
import { showConfirmationDialog } from "../../core/utils.js";
import { HTTP_EVENT_CLICK } from "../../core/common.js";

export class CompanySettingsPage extends PanelHandler {
    private companyNameInputId = 'company-name-input';
    private companyLegalIdInputId = 'legal-id-input';
    private companyVatIdInputId = 'vat-number-input';
    private saveBtnId = 'save-company-button';
    private deleteBtnId = 'delete-company-button';
    private addUserBtnId = 'add-user-button';
    private statusId = 'company-settings-status';
    private companyManager: CompanyManager;

    constructor(companyManager: CompanyManager) {
        super('company-settings-panel');
        this.companyManager = companyManager;
    }

    async init(): Promise<void> {
        await super.init();
        const saveBtn = document.getElementById(this.saveBtnId) as HTMLButtonElement;
        const deleteBtn = document.getElementById(this.deleteBtnId) as HTMLButtonElement;
        const addUserBtn = document.getElementById(this.addUserBtnId) as HTMLButtonElement;

        deleteBtn.addEventListener(HTTP_EVENT_CLICK, () => this.deleteCompanyClicked());
        saveBtn.addEventListener(HTTP_EVENT_CLICK, () => this.saveCompanyClicked());
        addUserBtn.addEventListener(HTTP_EVENT_CLICK, () => this.addUserClicked());
    }

    async deleteCompanyClicked(): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) return;

        const companyDetails = this.companyManager.getCompanyDetails();
        const companyName = companyDetails?.name || "";

        const statusEl = document.getElementById(this.statusId) as HTMLParagraphElement;
        if (statusEl) {
            statusEl.textContent = '';
            statusEl.className = 'settings-status';
        }

        const phrase = I18n.t('DELETE_COMPANY_PHRASE');
        const inputLabel = I18n.t('DELETE_COMPANY_INPUT_LABEL').replace('{phrase}', phrase);
        const confirmed = await showConfirmationDialog({
            title: I18n.t('DELETE_COMPANY_CONFIRM_TITLE'),
            message: I18n.t('DELETE_COMPANY_CONFIRM_MESSAGE').replace('{name}', companyName),
            confirmText: I18n.t('DELETE_COMPANY_CONFIRM_BUTTON'),
            cancelText: I18n.t('DELETE_COMPANY_CANCEL_BUTTON'),
            requiredPhrase: phrase,
            requiredPhraseLabel: inputLabel
        });

        if (!confirmed) return;

        try {
            await this.companyManager.deleteCompany(companyId);
            this.companyManager.selectCompany("");
        } catch (error: any) {
            console.error("Error deleting company:", error);
            if (statusEl) {
                statusEl.textContent = error.message || I18n.t('ERROR_SAVE_FAILED');
                statusEl.className = 'settings-status status-error';
            }
        }
    }

    async saveCompanyClicked(): Promise<void> {
        const companyNameHtmlElement = document.getElementById(this.companyNameInputId) as HTMLInputElement;
        const companyLegalIdHtmlElement = document.getElementById(this.companyLegalIdInputId) as HTMLInputElement;
        const companyVatIdHtmlElement = document.getElementById(this.companyVatIdInputId) as HTMLInputElement;
        const statusEl = document.getElementById(this.statusId) as HTMLParagraphElement;

        if (statusEl) {
            statusEl.textContent = '';
            statusEl.className = 'settings-status';
        }

        try {
            await this.companyManager.updateCompany(companyNameHtmlElement.value.trim(), companyLegalIdHtmlElement.value.trim(), companyVatIdHtmlElement.value.trim());
            if (statusEl) {
                statusEl.textContent = I18n.t('SAVE_SUCCESS');
                statusEl.className = 'settings-status status-success';
            }
        } catch (error: any) {
            console.error("Error updating company:", error);
            if (statusEl) {
                statusEl.textContent = error.message || I18n.t('ERROR_SAVE_FAILED');
                statusEl.className = 'settings-status status-error';
            }
        }
    }

    addUserClicked(): void {
        // TO-DO: Implement add user functionality.
    }

    refresh(): Promise<void> {
        const companyNameHtmlElement = document.getElementById(this.companyNameInputId) as HTMLInputElement;
        const companyLegalIdHtmlElement = document.getElementById(this.companyLegalIdInputId) as HTMLInputElement;
        const companyVatIdHtmlElement = document.getElementById(this.companyVatIdInputId) as HTMLInputElement;
        const statusEl = document.getElementById(this.statusId) as HTMLParagraphElement;

        if (statusEl) {
            statusEl.textContent = '';
            statusEl.className = 'settings-status';
        }

        const companyDetails = this.companyManager.getCompanyDetails();
        if (companyDetails) {
            companyNameHtmlElement.value = companyDetails.name || '';
            companyLegalIdHtmlElement.value = companyDetails.legalId || '';
            companyVatIdHtmlElement.value = companyDetails.vatId || '';
        } else {
            companyNameHtmlElement.value = 'No company selected';
            companyLegalIdHtmlElement.value = '';
            companyVatIdHtmlElement.value = '';
        }
        return Promise.resolve();
    }
}
