import { PanelHandler } from "../../core/pagemanager.js";
import { companies } from "../../proto/compiled_proto.js";
import { CompanyManager } from "./company_manager.js";

export class CompanySelectionPage extends PanelHandler {
    private companyManager: CompanyManager;
    private loadCompanySectionKey = 'load-company-section';
    private createCompanySectionKey = 'create-company-section';
    private companySelectDropdownId = 'company-select-dropdown';
    private loadCompanyButtonId = 'load-company-button';
    private createCompanyButtonId = 'create-company-button';
    private companyNameId = 'company-name-input';
    private newCompanyNameInputId = 'new-company-name-input';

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
            const currentCompanyId: string | null = this.companyManager.getCompanyId();
            companiesList.forEach(company => {
                const option = document.createElement('option');
                option.value = company.id || '';
                option.text = company.name || 'Unnamed Company';
                option.selected = company.id === currentCompanyId;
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

    async createNewCompany(): Promise<void> {
        const companyNameHtmlElement = document.getElementById(this.newCompanyNameInputId) as HTMLInputElement;
        const companyName: string = companyNameHtmlElement.value.trim();

        const companyTypeRadio = document.querySelector('input[name="comany-type"]:checked') as HTMLInputElement | null;
        const companyType = companyTypeRadio && companyTypeRadio.value === 'corporation'
            ? companies.CompanyProtoRow.CompanyType.COMPANY_TYPE_INCORPORATED
            : companies.CompanyProtoRow.CompanyType.COMPANY_TYPE_PRIVATE;

        try {
            await this.companyManager.createNewCompany(companyName, companyType);
        } catch (error) {
            console.error("Error creating company:", error);
        }
    }
}
