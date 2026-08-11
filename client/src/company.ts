import { PanelHandler } from "./pagemanager.js";
import { companies, common } from "./compiled_proto.js";
import { I18n } from "./i18n.js";
import { CompanySelectionPage } from "./companyselectionpage.js";
import { CompanySettingsPage } from "./companysettingspage.js";
import { TransactionManager } from "./transactions.js";
import { ChartOfAccounts, ChartOfAccountsPage } from "./accounts.js";

export { CompanySelectionPage } from "./companyselectionpage.js";
export { CompanySettingsPage } from "./companysettingspage.js";

export class CompanyManager {
    public readonly companySummaryPanelId = 'company-summary-panel';
    public readonly settingsPanelId = 'company-settings-panel';
    public readonly selectCompanyPanelId = 'select-company-panel';
    private getToken: () => Promise<string | null>;
    private cachedCompanies: companies.ICompanyProtoRow[] | null = null;
    public selectionPage: PanelHandler;
    public settingsPage: CompanySettingsPage;
    public chartOfAccountsPage: ChartOfAccountsPage;
    private onCompanySelectedCallback: (companyId: string) => void;
    private companyDetails: companies.ICompanyProtoRow | null = null;
    private transactions: TransactionManager | null = null;
    private chartOfAccounts: ChartOfAccounts | null = null;

    constructor(
        getToken: () => Promise<string | null>,
        onCompanySelected: (companyId: string) => void
    ) {
        this.getToken = getToken;
        this.onCompanySelectedCallback = onCompanySelected;
        this.selectionPage = new CompanySelectionPage(this);
        this.settingsPage = new CompanySettingsPage(this);
        this.chartOfAccountsPage = new ChartOfAccountsPage(this);
    }

    public selectCompany(companyId: string): void {
        this.companyDetails = this.cachedCompanies?.find(company => company.id === companyId) || null;
        this.transactions = null;
        this.chartOfAccounts = null;
        this.onCompanySelectedCallback(companyId);
    }

    public getChartOfAccounts(): ChartOfAccounts {
        if (!this.chartOfAccounts) {
            this.chartOfAccounts = new ChartOfAccounts(this);
        }
        return this.chartOfAccounts;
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
