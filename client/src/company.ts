import { PanelHandler } from "./pagemanager.js";
import { companies } from "./compiled_proto.js";

export class CompanyManager {
    public readonly settingsPanelId = 'company-settings-panel';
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
    private dropdown: HTMLSelectElement;
    private loadBtn: HTMLButtonElement;
    private companyManager: CompanyManager;

    constructor(companyManager: CompanyManager) {
        super(companyManager.settingsPanelId);
        this.companyManager = companyManager;
        this.dropdown = document.getElementById('company-select-dropdown') as HTMLSelectElement;
        this.loadBtn = document.getElementById('load-company-button') as HTMLButtonElement;
    }

    async init(): Promise<void> {
        await super.init();

        this.loadBtn.addEventListener('click', () => {
            const selectedCompanyId = this.dropdown.value;
            if (selectedCompanyId) {
                this.companyManager.selectCompany(selectedCompanyId);
            }
        });
    }

    async refresh(): Promise<void> {
        try {
            const companiesList = await this.companyManager.getCompanies(false);

            this.dropdown.innerHTML = '';

            if (companiesList.length === 0) {
                const option = document.createElement('option');
                option.text = 'No companies available';
                option.value = '';
                this.dropdown.appendChild(option);
                this.loadBtn.disabled = true;
                return;
            }

            this.loadBtn.disabled = false;
            companiesList.forEach(company => {
                const option = document.createElement('option');
                option.value = company.id || '';
                option.text = company.name || 'Unnamed Company';
                this.dropdown.appendChild(option);
            });
        } catch (error) {
            console.error("Error refreshing companies:", error);

            this.dropdown.innerHTML = '';
            const option = document.createElement('option');
            option.text = 'Error loading companies';
            option.value = '';
            this.dropdown.appendChild(option);
            this.loadBtn.disabled = true;
        }
    }
}


class CompanySettingsPage extends PanelHandler {
    private companyManager: CompanyManager;
    private companyNameHtmlElement!: HTMLInputElement;
    private companyLegalIdHtmlElement!: HTMLInputElement;
    private saveBtn!: HTMLButtonElement;
    private deleteBtn!: HTMLButtonElement;
    private addUserBtn!: HTMLButtonElement;

    constructor(companyManager: CompanyManager) {
        super('company-settings-panel');
        this.companyManager = companyManager;
    }

    async init(): Promise<void> {
        await super.init();
        this.companyNameHtmlElement = document.getElementById('company-name-input') as HTMLInputElement;
        this.companyLegalIdHtmlElement = document.getElementById('legal-id-input') as HTMLInputElement;
        this.saveBtn = document.getElementById('save-company-button') as HTMLButtonElement;
        this.deleteBtn = document.getElementById('delete-company-button') as HTMLButtonElement;
        this.addUserBtn = document.getElementById('add-user-button') as HTMLButtonElement;

        this.deleteBtn.addEventListener('click', () => this.deleteCompanyClicked());
        this.saveBtn.addEventListener('click', () => this.saveCompanyClicked());
        this.addUserBtn.addEventListener('click', () => this.addUserClicked());
    }


    deleteCompanyClicked(): void {
        // TO-DO: Implement delete company functionality.
    }

    saveCompanyClicked(): void {
        // TO-DO: Implement save company functionality.
    }

    addUserClicked(): void {
        // TO-DO: Implement add user functionality.
    }

    refresh(): Promise<void> {
        const companyDetails = this.companyManager.getCompanyDetails();
        if (companyDetails) {
            this.companyNameHtmlElement.value = companyDetails.name || '';
            this.companyLegalIdHtmlElement.value = companyDetails.legalId || '';
        } else {
            this.companyNameHtmlElement.value = 'No company selected';
            this.companyLegalIdHtmlElement.value = '';
        }
        return Promise.resolve();
    }
}
