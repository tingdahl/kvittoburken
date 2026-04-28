import { PanelHandler } from "./pagemanager.js";
import { companies, common } from "./compiled_proto.js";
import { I18n } from "./i18n.js";

export class CompanyManager {
    public readonly companySummaryPanelId = 'company-summary-panel';
    public readonly settingsPanelId = 'company-settings-panel';
    public readonly selectCompanyPanelId = 'select-company-panel';
    private getToken: () => Promise<string | null>;
    private cachedCompanies: companies.ICompanyProtoRow[] | null = null;
    public selectionPage: PanelHandler;
    public settingsPage: CompanySettingsPage;
    private onCompanySelectedCallback: (companyId: string) => void;
    private companyDetails: companies.ICompanyProtoRow | null = null;

    constructor(
        getToken: () => Promise<string | null>,
        onCompanySelected: (companyId: string) => void
    ) {
        this.getToken = getToken;
        this.onCompanySelectedCallback = onCompanySelected;
        this.selectionPage = new CompanySelectionPage(this);
        this.settingsPage = new CompanySettingsPage(this);
    }

    public selectCompany(companyId: string): void {
        this.companyDetails = this.cachedCompanies?.find(company => company.id === companyId) || null;
        this.onCompanySelectedCallback(companyId);
    }

    async getCompanies(forceRefresh: boolean = false): Promise<companies.ICompanyProtoRow[]> {
        if (!this.cachedCompanies || forceRefresh) {
            this.cachedCompanies = await this.fetchCompaniesFromApi();

            if (this.cachedCompanies && this.cachedCompanies.length === 1) {
                this.selectCompany(this.cachedCompanies[0].id!);
            }

        }

        return this.cachedCompanies;
    }

    async createNewCompany(companyName: string): Promise<void> {
        const token = await this.getToken();
        const headers: Record<string, string> = {};
        if (token) {
            headers['Authorization'] = `Bearer ${token}`;
        }

        const msg = companies.CompanyProtoRow.create({ name: companyName });
        const encoded = companies.CompanyProtoRow.encode(msg).finish();

        headers['Content-Type'] = 'application/x-protobuf';
        const response = await fetch('/api/companies', {
            method: 'POST',
            headers,
            body: encoded.slice().buffer as ArrayBuffer,
        });
        if (!response.ok) {
            throw new Error(`Failed to create company: ${response.statusText}`);
        }

        await this.fetchCompaniesFromApi();
        const company = this.cachedCompanies?.find(company => company.name === companyName);
        if (company) {
            this.selectCompany(company.id!);
        }
    }

    async updateCompany(companyName: string, legalId: string, vatId: string): Promise<void> {
        const companyId = this.companyDetails?.id;
        if (!companyId) {
            throw new Error(I18n.t('ERROR_SAVE_FAILED'));
        }

        const token = await this.getToken();
        const headers: Record<string, string> = {};
        if (token) {
            headers['Authorization'] = `Bearer ${token}`;
        }

        const msg = companies.CompanyProtoRow.create({ id: companyId, name: companyName, legalId, vatId });
        const encoded = companies.CompanyProtoRow.encode(msg).finish();

        headers['Content-Type'] = 'application/x-protobuf';
        
        let response: Response;
        try {
            response = await fetch(`/api/companies/${companyId}`, {
                method: 'PUT',
                headers,
                body: encoded.slice().buffer as ArrayBuffer,
            });
        } catch (e) {
            throw new Error(I18n.t('ERROR_SAVE_NETWORK'));
        }

        if (response.status === 422) {
            try {
                const buffer = await response.arrayBuffer();
                const apiError = common.ApiError.decode(new Uint8Array(buffer));
                throw new Error(I18n.t(apiError.errorKey));
            } catch (e) {
                if (e instanceof Error && e.message !== 'Failed to decode validation error') {
                    throw e;
                }
                throw new Error(I18n.t('ERROR_SAVE_FAILED'));
            }
        }

        if (!response.ok) {
            throw new Error(I18n.t('ERROR_SAVE_FAILED'));
        }

        try {
            const buffer = await response.arrayBuffer();
            const updated = companies.CompanyProtoRow.decode(new Uint8Array(buffer));
            this.companyDetails = updated;

            if (this.cachedCompanies) {
                const idx = this.cachedCompanies.findIndex(c => c.id === companyId);
                if (idx >= 0) {
                    this.cachedCompanies[idx] = updated;
                }
            }
        } catch (e) {
            await this.fetchCompaniesFromApi();
        }
    }


    getCompanyDetails(): companies.ICompanyProtoRow | null {
        return this.companyDetails;
    }

    getCompanyId(): string | null {
        return this.companyDetails?.id || null;
    }

    private async fetchCompaniesFromApi(): Promise<companies.ICompanyProtoRow[]> {
        const token = await this.getToken();
        const headers: Record<string, string> = {};
        if (token) {
            headers['Authorization'] = `Bearer ${token}`;
        }

        const response = await fetch('/api/companies', { headers });
        if (!response.ok) {
            throw new Error(`Failed to fetch companies: ${response.statusText}`);
        }
        const buffer = await response.arrayBuffer();
        const payload = new Uint8Array(buffer);

        const decoded = companies.CompaniesProto.decode(payload);
        return decoded.companies || [];
    }
}

class CompanySelectionPage extends PanelHandler {
    private companyManager: CompanyManager;
    private loadCompanySectionKey = 'load-company-section';
    private createCompanySectionKey = 'create-company-section';
    private companySelectDropdownId = 'company-select-dropdown';
    private loadCompanyButtonId = 'load-company-button';
    private createCompanyButtonId = 'create-company-button';
    private companyNameId = 'company-name-input';
    private newCompanyNameInputId = 'new-company-name-input'

    constructor(companyManager: CompanyManager) {
        super(companyManager.selectCompanyPanelId);
        this.companyManager = companyManager;
    }

    async init(): Promise<void> {
        await super.init();
        document.getElementById(this.loadCompanyButtonId)!.addEventListener('click', () => this.loadCompany());
        document.getElementById(this.createCompanyButtonId)!.addEventListener('click', () => this.createNewCompany());
    }

    async refresh(): Promise<void> {
        try {
            const companiesList = await this.companyManager.getCompanies(false);

            const dropdown = document.getElementById(this.companySelectDropdownId) as HTMLSelectElement;
            dropdown.innerHTML = '';

            if (companiesList.length < 2) {
                document.getElementById(this.loadCompanySectionKey)!.style.display = 'none';
                return;
            }

            document.getElementById(this.createCompanySectionKey)!.style.display = 'block';
            companiesList.forEach(company => {
                const option = document.createElement('option');
                option.value = company.id || '';
                option.text = company.name || 'Unnamed Company';
                dropdown.appendChild(option);
            });
        } catch (error) {
            console.error("Error refreshing companies:", error);

            const dropdown = document.getElementById(this.companySelectDropdownId) as HTMLSelectElement;
            dropdown.innerHTML = '';
            const option = document.createElement('option');
            option.text = 'Error loading companies';
            option.value = '';
            dropdown.appendChild(option);
        }
    }

    loadCompany(): void {
        const dropdown = document.getElementById(this.companySelectDropdownId) as HTMLSelectElement;
        const selectedCompanyId = dropdown.value;

        this.companyManager.selectCompany(selectedCompanyId);
    }

    createNewCompany(): void {
        const companyNameHtmlElement = document.getElementById(this.newCompanyNameInputId) as HTMLInputElement;
        const companyName: string = companyNameHtmlElement.value.trim()
        try {
            this.companyManager.createNewCompany(companyName);
        } catch (error) {
            console.error("Error creating company:", error);
        }
    }
}


class CompanySettingsPage extends PanelHandler {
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
