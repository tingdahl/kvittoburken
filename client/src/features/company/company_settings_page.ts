import { PanelHandler } from "../../core/pagemanager.js";
import { I18n } from "../../core/i18n.js";
import { CompanyManager } from "./company_manager.js";
import { showConfirmationDialog, dateStringFromDateNumber, runWithBusy } from "../../core/utils.js";
import { HTTP_EVENT_CLICK, HEADER_AUTHORIZATION, CLASS_HIDDEN, getAuthBearerString, getCompanyApiPath } from "../../core/common.js";
import { siteadmin } from "../../proto/compiled_proto.js";

export class CompanySettingsPage extends PanelHandler {
    private companyNameInputId = 'company-name-input';
    private companyLegalIdInputId = 'legal-id-input';
    private companyVatIdInputId = 'vat-number-input';
    private companyPaidUntilContainerId = 'paid-until-container';
    private companyPaidUntilInputId = 'paid-until-input';
    private saveBtnId = 'save-company-button';
    private deleteBtnId = 'delete-company-button';
    private addUserBtnId = 'add-user-button';
    private exportBtnId = 'export-company-button';
    private statusId = 'company-settings-status';
    private companyManager: CompanyManager;

    constructor(companyManager: CompanyManager) {
        super('company-settings-panel');
        this.companyManager = companyManager;
    }

    async init(): Promise<void> {
        await super.init();
        const saveBtn = document.getElementById(this.saveBtnId) as HTMLButtonElement | null;
        const deleteBtn = document.getElementById(this.deleteBtnId) as HTMLButtonElement | null;
        const addUserBtn = document.getElementById(this.addUserBtnId) as HTMLButtonElement | null;
        const exportBtn = document.getElementById(this.exportBtnId) as HTMLButtonElement | null;

        deleteBtn?.addEventListener(HTTP_EVENT_CLICK, () => this.deleteCompanyClicked());
        saveBtn?.addEventListener(HTTP_EVENT_CLICK, () => this.saveCompanyClicked());
        addUserBtn?.addEventListener(HTTP_EVENT_CLICK, () => this.addUserClicked());
        exportBtn?.addEventListener(HTTP_EVENT_CLICK, () => this.exportCompanyClicked());
    }

    async exportCompanyClicked(): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) return;

        const statusEl = document.getElementById(this.statusId) as HTMLParagraphElement | null;
        const exportBtn = document.getElementById(this.exportBtnId) as HTMLButtonElement | null;

        if (statusEl) {
            statusEl.textContent = I18n.t('EXPORT_COMPANY_DOWNLOADING') || 'Exporting company data...';
            statusEl.className = 'settings-status';
        }

        try {
            await runWithBusy(async () => {
                const token = await this.companyManager.getToken();
                const headers: Record<string, string> = {};
                if (token) {
                    headers[HEADER_AUTHORIZATION] = getAuthBearerString(token);
                }

                const response = await fetch(getCompanyApiPath(companyId, 'export'), { headers });
                if (!response.ok) {
                    throw new Error(`Export failed: ${response.statusText}`);
                }

                const blob = await response.blob();
                const url = URL.createObjectURL(blob);
                const a = document.createElement('a');
                a.href = url;
                a.download = `company-${companyId}-export.zip`;
                document.body.appendChild(a);
                a.click();
                document.body.removeChild(a);
                URL.revokeObjectURL(url);
            }, {
                button: exportBtn,
                message: I18n.t('EXPORT_COMPANY_DOWNLOADING') || 'Exporting company data...',
            });

            if (statusEl) {
                statusEl.textContent = I18n.t('EXPORT_COMPANY_SUCCESS') || 'Export completed successfully.';
                statusEl.className = 'settings-status status-success';
            }
        } catch (error: any) {
            console.error("Error exporting company:", error);
            if (statusEl) {
                statusEl.textContent = error.message || I18n.t('ERROR_SAVE_FAILED');
                statusEl.className = 'settings-status status-error';
            }
        }
    }

    async deleteCompanyClicked(): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) return;

        const companyDetails = this.companyManager.getCompanyDetails();
        const companyName = companyDetails?.name || "";

        const statusEl = document.getElementById(this.statusId) as HTMLParagraphElement;
        const deleteBtn = document.getElementById(this.deleteBtnId) as HTMLButtonElement | null;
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
            await runWithBusy(async () => {
                await this.companyManager.deleteCompany(companyId);
                this.companyManager.selectCompany("");
            }, {
                button: deleteBtn,
            });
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
        const saveBtn = document.getElementById(this.saveBtnId) as HTMLButtonElement | null;
        const statusEl = document.getElementById(this.statusId) as HTMLParagraphElement;

        if (statusEl) {
            statusEl.textContent = '';
            statusEl.className = 'settings-status';
        }

        try {
            await runWithBusy(async () => {
                await this.companyManager.updateCompany(companyNameHtmlElement.value.trim(), companyLegalIdHtmlElement.value.trim(), companyVatIdHtmlElement.value.trim());
            }, {
                button: saveBtn,
            });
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

    async refresh(): Promise<void> {
        const companyNameHtmlElement = document.getElementById(this.companyNameInputId) as HTMLInputElement;
        const companyLegalIdHtmlElement = document.getElementById(this.companyLegalIdInputId) as HTMLInputElement;
        const companyVatIdHtmlElement = document.getElementById(this.companyVatIdInputId) as HTMLInputElement;
        const statusEl = document.getElementById(this.statusId) as HTMLParagraphElement;

        if (statusEl) {
            statusEl.textContent = '';
            statusEl.className = 'settings-status';
        }

        const companyId = this.companyManager.getCompanyId();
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

        const companyPaidUntilContainer = document.getElementById(this.companyPaidUntilContainerId) as HTMLElement | null;
        const companyPaidUntilHtmlElement = document.getElementById(this.companyPaidUntilInputId) as HTMLInputElement | null;

        if (companyPaidUntilContainer) {
            companyPaidUntilContainer.classList.add(CLASS_HIDDEN);
        }
        if (companyPaidUntilHtmlElement) {
            companyPaidUntilHtmlElement.value = '';
        }

        if (companyId) {
            try {
                const token = await this.companyManager.getToken();
                const headers: Record<string, string> = {};
                if (token) {
                    headers[HEADER_AUTHORIZATION] = getAuthBearerString(token);
                }
                const response = await fetch(getCompanyApiPath(companyId, 'billing'), { headers });
                if (response.ok) {
                    const buffer = await response.arrayBuffer();
                    const data = siteadmin.CompanyAdminSettingsProto.decode(new Uint8Array(buffer));
                    if (data && data.paidUntilDateid && data.paidUntilDateid > 0) {
                        if (companyPaidUntilHtmlElement) {
                            companyPaidUntilHtmlElement.value = dateStringFromDateNumber(data.paidUntilDateid);
                        }
                        companyPaidUntilContainer?.classList.remove(CLASS_HIDDEN);
                    }
                }
            } catch {
                // If billing endpoint fails or is omitted in deployment, leave container hidden
            }
        }
    }
}
