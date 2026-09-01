import { PanelHandler, PageManager } from "../../core/pagemanager.js";
import { companies } from "../../proto/compiled_proto.js";
import { I18n } from "../../core/i18n.js";
import { CompanyManager, isCompanyDeleted } from "./company_manager.js";
import { HTTP_EVENT_CLICK } from "../../core/common.js";
import { showConfirmationDialog, runWithBusy } from "../../core/utils.js";

export class CompanySelectionPage extends PanelHandler {
    private companyManager: CompanyManager;
    private pageManager?: PageManager;
    private loadCompanySectionKey = 'load-company-section';
    private createCompanySectionKey = 'create-company-section';
    private companySelectDropdownId = 'company-select-dropdown';
    private loadCompanyButtonId = 'load-company-button';
    private createCompanyButtonId = 'create-company-button';
    private importCompanyButtonId = 'import-company-button';
    private importCompanyFileInputId = 'import-company-file-input';
    private newCompanyNameInputId = 'new-company-name-input';

    constructor(companyManager: CompanyManager, pageManager?: PageManager) {
        super(companyManager.selectCompanyPanelId);
        this.companyManager = companyManager;
        this.pageManager = pageManager;
    }

    async init(): Promise<void> {
        await super.init();
        const loadBtn = document.getElementById(this.loadCompanyButtonId);
        if (loadBtn) {
            loadBtn.addEventListener(HTTP_EVENT_CLICK, () => this.loadCompany());
        }
        const createBtn = document.getElementById(this.createCompanyButtonId);
        if (createBtn) {
            createBtn.addEventListener(HTTP_EVENT_CLICK, () => this.createNewCompany());
        }
        const importBtn = document.getElementById(this.importCompanyButtonId);
        const importFileInput = document.getElementById(this.importCompanyFileInputId) as HTMLInputElement | null;
        if (importBtn && importFileInput) {
            importBtn.addEventListener(HTTP_EVENT_CLICK, () => {
                importFileInput.click();
            });
            importFileInput.addEventListener('change', async () => {
                const file = importFileInput.files?.[0];
                if (file) {
                    await this.importCompanyFile(file, importBtn);
                    importFileInput.value = '';
                }
            });
        }
    }

    async refresh(): Promise<void> {
        const loadSection = document.getElementById(this.loadCompanySectionKey);
        const createSection = document.getElementById(this.createCompanySectionKey);
        const dropdown = document.getElementById(this.companySelectDropdownId) as HTMLSelectElement | null;

        if (createSection) {
            createSection.style.display = 'block';
        }

        try {
            const companiesList = await this.companyManager.getCompanies(false);

            if (dropdown) {
                dropdown.innerHTML = '';
            }

            if (!companiesList || companiesList.length === 0) {
                if (loadSection) {
                    loadSection.style.display = 'none';
                }
                return;
            }

            if (loadSection) {
                loadSection.style.display = 'block';
            }

            if (dropdown) {
                const currentCompanyId: string | null = this.companyManager.getCompanyId();
                companiesList.forEach(company => {
                    const isDeleted = isCompanyDeleted(company);
                    const option = document.createElement('option');
                    option.value = company.id != null ? String(company.id) : '';
                    const deletedBadge = isDeleted ? ` ${I18n.t('COMPANY_DELETED_BADGE', undefined, '(borttaget)')}` : '';
                    const prefix = isDeleted ? '⛔ ' : '';
                    option.text = `${prefix}${company.name || 'Unnamed Company'}${deletedBadge}`;
                    option.selected = String(company.id) === currentCompanyId;
                    if (isDeleted) {
                        option.dataset.deleted = 'true';
                    }
                    dropdown.appendChild(option);
                });
            }
        } catch (error) {
            console.error("Error refreshing companies:", error);
            if (dropdown) {
                dropdown.innerHTML = '';
                const option = document.createElement('option');
                option.text = 'Error loading companies';
                option.value = '';
                dropdown.appendChild(option);
            }
        }
    }

    async loadCompany(): Promise<void> {
        const dropdown = document.getElementById(this.companySelectDropdownId) as HTMLSelectElement | null;
        if (!dropdown) return;
        const selectedCompanyId = dropdown.value;
        if (!selectedCompanyId) return;

        const loadBtn = document.getElementById(this.loadCompanyButtonId) as HTMLButtonElement | null;

        try {
            const companiesList = await this.companyManager.getCompanies(false);
            const targetCompany = companiesList.find(c => String(c.id) === selectedCompanyId);
            const isDeleted = isCompanyDeleted(targetCompany);

            if (isDeleted) {
                const companyName = targetCompany?.name || '';
                const confirmed = await showConfirmationDialog({
                    title: I18n.t('UNDELETE_COMPANY_CONFIRM_TITLE', undefined, 'Återställ borttaget företag'),
                    message: I18n.t('UNDELETE_COMPANY_CONFIRM_MESSAGE', { name: companyName }, `Företaget "${companyName}" är markerat som borttaget. Vill du återställa det?`),
                    confirmText: I18n.t('UNDELETE_COMPANY_CONFIRM_BUTTON', undefined, 'Ja, återställ'),
                    cancelText: I18n.t('UNDELETE_COMPANY_CANCEL_BUTTON', undefined, 'Avbryt'),
                });

                if (!confirmed) {
                    return;
                }

                await runWithBusy(async () => {
                    await this.companyManager.undeleteCompany(selectedCompanyId);
                    await this.refresh();
                }, {
                    button: loadBtn,
                });
            }

            this.companyManager.selectCompany(selectedCompanyId);
        } catch (error: any) {
            console.error("Error loading company:", error);
            alert(error?.message || I18n.t('ERROR_UNDELETE_FAILED') || 'Kunde inte återställa företaget');
        }
    }


    async createNewCompany(): Promise<void> {
        const companyNameHtmlElement = document.getElementById(this.newCompanyNameInputId) as HTMLInputElement | null;
        if (!companyNameHtmlElement) return;
        const companyName: string = companyNameHtmlElement.value.trim();
        if (!companyName) {
            alert(I18n.t('ERROR_COMPANY_NAME_REQUIRED') || 'Företagsnamn krävs');
            return;
        }

        const companyTypeRadio = (document.querySelector('input[name="company-type"]:checked') ||
            document.querySelector('input[name="comany-type"]:checked')) as HTMLInputElement | null;
        const companyType = companyTypeRadio && companyTypeRadio.value === 'corporation'
            ? companies.CompanyProtoRow.CompanyType.COMPANY_TYPE_INCORPORATED
            : companies.CompanyProtoRow.CompanyType.COMPANY_TYPE_PRIVATE;

        const createBtn = document.getElementById(this.createCompanyButtonId) as HTMLButtonElement | null;

        try {
            await runWithBusy(async () => {
                await this.companyManager.createNewCompany(companyName, companyType);
                companyNameHtmlElement.value = '';
                if (this.pageManager) {
                    await this.pageManager.showPanel(this.companyManager.settingsPanelId);
                }
            }, {
                button: createBtn,
                busyText: I18n.t('CREATING_COMPANY', undefined, 'Skapar företag...'),
                message: I18n.t('CREATING_COMPANY', undefined, 'Skapar företag...'),
            });
        } catch (error: any) {
            console.error("Error creating company:", error);
            alert(error?.message || I18n.t('ERROR_SAVE_FAILED') || 'Kunde inte skapa företag');
        }
    }

    async importCompanyFile(file: File, triggerButton?: HTMLElement | null): Promise<void> {
        try {
            await runWithBusy(async (updateModal) => {
                await this.companyManager.importCompanyZip(file, (stepText, _percent) => {
                    updateModal?.({
                        message: stepText,
                        busyText: stepText,
                    });
                });
                if (this.pageManager) {
                    await this.pageManager.showPanel(this.companyManager.settingsPanelId);
                }
            }, {
                button: triggerButton || undefined,
                busyText: I18n.t('IMPORTING_COMPANY', undefined, 'Importerar företag...'),
                message: I18n.t('IMPORTING_COMPANY', undefined, 'Importerar företag...'),
            });
        } catch (error: any) {
            console.error("Error importing company:", error);
            alert(error?.message || I18n.t('ERROR_IMPORT_FAILED', undefined, 'Kunde inte importera företaget'));
        }
    }
}
