import { PanelHandler } from "./pagemanager.js";
import { companies } from "./compiled_proto.js";

export class CompanyManager {
    private getToken: () => Promise<string | null>;
    private cachedCompanies: companies.ICompanyProtoRow[] | null = null;
    public selectionPage: PanelHandler;
    private onCompanyLoadedCallback: (companyId: string) => void;

    constructor(
        getToken: () => Promise<string | null>,
        onCompanyLoaded: (companyId: string) => void
    ) {
        this.getToken = getToken;
        this.onCompanyLoadedCallback = onCompanyLoaded;
        this.selectionPage = new CompanySelectionPage(this);
    }

    public onCompanySelected(companyId: string): void {
        this.onCompanyLoadedCallback(companyId);
    }

    async getCompanies(forceRefresh: boolean = false): Promise<companies.ICompanyProtoRow[]> {
        if (!this.cachedCompanies || forceRefresh) {
            this.cachedCompanies = await this.fetchCompaniesFromApi();
        }
        return this.cachedCompanies;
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
        super('select-company-panel');
        this.companyManager = companyManager;
        this.dropdown = document.getElementById('company-select-dropdown') as HTMLSelectElement;
        this.loadBtn = document.getElementById('load-company-button') as HTMLButtonElement;
    }

    async init(): Promise<void> {
        await super.init();

        this.loadBtn.addEventListener('click', () => {
            const selectedCompanyId = this.dropdown.value;
            if (selectedCompanyId) {
                this.companyManager.onCompanySelected(selectedCompanyId);
            }
        });
    }

    async refresh(): Promise<void> {
        try {
            const companiesList = await this.companyManager.getCompanies(true);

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
