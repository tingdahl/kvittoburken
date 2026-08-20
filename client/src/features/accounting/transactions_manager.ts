import { transactions } from "../../proto/compiled_proto.js";
import { fetchSignedUrlData } from "../../core/utils.js";
import type { CompanyManager } from "../company/company_manager.js";

export class TransactionManager {
    private cache: transactions.ITransactionRowProto[] | null = null;
    public companyManager: CompanyManager;

    constructor(companyManager: CompanyManager) {
        this.cache = [];
        this.companyManager = companyManager;
    }

    async getTransactions(forceRefresh: boolean = false): Promise<transactions.ITransactionRowProto[]> {
        if (this.cache && !forceRefresh) {
            return this.cache;
        }

        await this.fetchTransactions();
        return this.cache || [];
    }

    removeLastTransation() {
        //TODO
    }

    async fetchTransactions() {
        this.cache = [];
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) return;

        try {
            const headers = await this.companyManager.setAuthorizationHeaders({});
            const buffer = await fetchSignedUrlData(`/api/v1/companies/${companyId}/transactions`, { headers });
            const payload = new Uint8Array(buffer);

            const decoded = transactions.TransactionTableProto.decode(payload);
            this.cache = decoded.rows || [];
        } catch (error) {
            console.error("Failed to fetch transactions:", error);
            this.cache = [];
        }
    }
}
