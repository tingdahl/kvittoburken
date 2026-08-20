import type { CompanyManager } from "../company/company_manager.js";
import { transactions } from "../../proto/compiled_proto.js";
import { fetchSignedUrlData } from "../../core/utils.js";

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
}
