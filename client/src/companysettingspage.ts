import { PanelHandler } from "./pagemanager.js";
import { I18n } from "./i18n.js";
import { CompanyManager } from "./company.js";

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

        deleteBtn.addEventListener('click', () => this.deleteCompanyClicked());
        saveBtn.addEventListener('click', () => this.saveCompanyClicked());
        addUserBtn.addEventListener('click', () => this.addUserClicked());
    }

    deleteCompanyClicked(): void {
        // TO-DO: Implement delete company functionality.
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
