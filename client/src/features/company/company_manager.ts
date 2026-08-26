import { companies, common } from "../../proto/compiled_proto.js";
import { I18n } from "../../core/i18n.js";
import { AccountingManager } from "../accounting/accounting_manager.js";
import { FilesManager } from "../files/files_manager.js";
import { BankingManager } from "../banking/banking_manager.js";

const LAST_COMPANY_ID_KEY = 'kvittoburken_last_company_id';

export class CompanyManager {
    public readonly companySummaryPanelId = 'company-summary-panel';
    public readonly settingsPanelId = 'company-settings-panel';
    public readonly selectCompanyPanelId = 'select-company-panel';
    public getToken: () => Promise<string | null>;
    private cachedCompanies: companies.ICompanyProtoRow[] | null = null;
    private onCompanyChangedCallback: (companyId: string) => void;
    private companyDetails: companies.ICompanyProtoRow | null = null;
    private accountingManager: AccountingManager | null = null;
    private filesManager: FilesManager | null = null;
    private bankingManager: BankingManager | null = null;

    constructor(
        getToken: () => Promise<string | null>,
        onCompanySelected: (companyId: string) => void
    ) {
        this.getToken = getToken;
        this.onCompanyChangedCallback = onCompanySelected;
    }

    public selectCompany(companyId: string | number | any): void {
        const compIdStr = String(companyId);
        this.companyDetails = this.cachedCompanies?.find(company => String(company.id) === compIdStr) || null;
        this.accountingManager = null;
        this.filesManager = null;
        this.bankingManager = null;
        try {
            localStorage.setItem(LAST_COMPANY_ID_KEY, compIdStr);
        } catch {}
        this.onCompanyChangedCallback(compIdStr);
    }

    async deleteCompany(companyId: string | number | any): Promise<void> {
        const compIdStr = String(companyId);
        const headers = await this.setAuthorizationHeaders({});

        const response = await fetch(`/api/v1/companies/${compIdStr}`, {
            method: 'DELETE',
            headers,
        });

        if (!response.ok) {
            throw new Error(I18n.t('ERROR_DELETE_FAILED'));
        }

        if (String(this.companyDetails?.id) === compIdStr) {
            this.companyDetails = null;
            try {
                localStorage.removeItem(LAST_COMPANY_ID_KEY);
            } catch {}
        }

        if (this.cachedCompanies) {
            const idx = this.cachedCompanies.findIndex(c => String(c.id) === compIdStr);
            if (idx >= 0) {
                this.cachedCompanies.splice(idx, 1);
            }
        }
    }

    public getAccountingManager(): AccountingManager {
        if (!this.accountingManager) {
            this.accountingManager = new AccountingManager(this);
        }
        return this.accountingManager;
    }

    public getFilesManager(): FilesManager {
        if (!this.filesManager) {
            this.filesManager = new FilesManager(this);
        }
        return this.filesManager;
    }

    public getBankingManager(): BankingManager {
        if (!this.bankingManager) {
            this.bankingManager = new BankingManager(this);
        }
        return this.bankingManager;
    }

    public getCurrency(): string {
        return this.companyDetails?.currency || 'SEK';
    }

    async getCompanies(forceRefresh: boolean = false): Promise<companies.ICompanyProtoRow[]> {
        if (!this.cachedCompanies || forceRefresh) {
            this.cachedCompanies = await this.fetchCompaniesFromApi();

            if (this.cachedCompanies && this.cachedCompanies.length > 0) {
                let savedId: string | null = null;
                try {
                    savedId = localStorage.getItem(LAST_COMPANY_ID_KEY);
                } catch {}

                const matching = savedId ? this.cachedCompanies.find(c => String(c.id) === savedId) : null;
                if (matching?.id != null) {
                    this.selectCompany(matching.id);
                } else if (this.cachedCompanies.length === 1 && this.cachedCompanies[0].id != null) {
                    this.selectCompany(this.cachedCompanies[0].id);
                }
            }
        }

        return this.cachedCompanies;
    }

    async createNewCompany(companyName: string, companyType: companies.CompanyProtoRow.CompanyType): Promise<void> {
        const headers = await this.setAuthorizationHeaders({});

        const msg = companies.CompanyProtoRow.create({ name: companyName, companyType: companyType });
        const encoded = companies.CompanyProtoRow.encode(msg).finish();

        headers['Content-Type'] = 'application/x-protobuf';
        const response = await fetch('/api/v1/companies', {
            method: 'POST',
            headers,
            body: encoded.slice().buffer as ArrayBuffer,
        });
        if (!response.ok) {
            throw new Error(`Failed to create company: ${response.statusText}`);
        }

        let createdId: string | null = null;
        try {
            const resJson = await response.json();
            if (resJson?.id != null) {
                createdId = String(resJson.id);
            }
        } catch {
            // Ignore JSON decode errors
        }

        this.cachedCompanies = await this.fetchCompaniesFromApi();
        if (createdId) {
            this.selectCompany(createdId);
        } else {
            const company = this.cachedCompanies?.find(company => company.name === companyName);
            if (company?.id != null) {
                this.selectCompany(company.id);
            }
        }
    }

    async updateCompany(companyName: string, legalId: string, vatId: string): Promise<void> {
        const companyId = this.companyDetails?.id;
        if (companyId == null) {
            throw new Error(I18n.t('ERROR_SAVE_FAILED'));
        }

        const compIdStr = String(companyId);
        const headers = await this.setAuthorizationHeaders({});

        const msg = companies.CompanyProtoRow.create({ id: companyId, name: companyName, legalId, vatId });
        const encoded = companies.CompanyProtoRow.encode(msg).finish();

        headers['Content-Type'] = 'application/x-protobuf';

        let response: Response;
        try {
            response = await fetch(`/api/v1/companies/${compIdStr}`, {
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
                const idx = this.cachedCompanies.findIndex(c => String(c.id) === compIdStr);
                if (idx >= 0) {
                    this.cachedCompanies[idx] = updated;
                }
            }
        } catch (e) {
            this.cachedCompanies = await this.fetchCompaniesFromApi();
        }

        this.onCompanyChangedCallback(compIdStr);
    }

    getCompanyDetails(): companies.ICompanyProtoRow | null {
        return this.companyDetails;
    }

    getCompanyId(): string | null {
        return this.companyDetails?.id != null ? String(this.companyDetails.id) : null;
    }

    private async fetchCompaniesFromApi(): Promise<companies.ICompanyProtoRow[]> {
        const headers = await this.setAuthorizationHeaders({});

        const response = await fetch('/api/v1/companies', { headers });
        if (!response.ok) {
            throw new Error(`Failed to fetch companies: ${response.statusText}`);
        }
        const buffer = await response.arrayBuffer();
        const payload = new Uint8Array(buffer);

        const decoded = companies.CompaniesProto.decode(payload);
        return decoded.companies || [];
    }

    async setAuthorizationHeaders(headers: Record<string, string>): Promise<Record<string, string>> {
        const token = await this.getToken();
        if (token) {
            headers['Authorization'] = `Bearer ${token}`;
        }
        return headers;
    }
}
