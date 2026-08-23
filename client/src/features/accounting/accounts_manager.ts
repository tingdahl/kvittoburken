import type { CompanyManager } from "../company/company_manager.js";
import { transactions, common } from "../../proto/compiled_proto.js";
import { fetchSignedUrlData } from "../../core/utils.js";
import { I18n } from "../../core/i18n.js";

export class ChartOfAccounts {
    private cachedAccounts: transactions.IAccountsTableProto | null = null;
    private companyManager: CompanyManager;

    constructor(companyManager: CompanyManager) {
        this.companyManager = companyManager;
        this.cachedAccounts = null;
    }

    async getAccounts(): Promise<transactions.IAccountsTableProto> {
        if (this.cachedAccounts === null) {
            this.cachedAccounts = await this.fetchAccounts();
        }
        // eslint-disable-next-line @typescript-eslint/no-non-null-assertion
        return this.cachedAccounts!;
    }

    async fetchAccounts(): Promise<transactions.IAccountsTableProto> {
        const headers = await this.companyManager.setAuthorizationHeaders({});
        const data = await fetchSignedUrlData(`/api/v1/companies/${this.companyManager.getCompanyId()}/accounts`, { headers });
        return transactions.AccountsTableProto.decode(new Uint8Array(data));
    }

    async deleteAccount(accountNumber: number): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        const response = await fetch(`/api/v1/companies/${companyId}/account/${accountNumber}`, {
            method: 'DELETE',
            headers
        });

        if (!response.ok) {
            let errorMsg = `Server error: ${response.status} ${response.statusText}`;
            try {
                const buffer = await response.arrayBuffer();
                const apiError = common.ApiError.decode(new Uint8Array(buffer));
                if (apiError.errorKey) {
                    errorMsg = I18n.t(apiError.errorKey);
                } else if (apiError.error) {
                    errorMsg = apiError.error;
                }
            } catch (_) {}
            throw new Error(errorMsg);
        }

        this.cachedAccounts = null;
    }
}
