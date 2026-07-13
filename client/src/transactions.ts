import { transactions } from "./compiled_proto.js";
import { PanelHandler } from "./pagemanager.js";

export class TransactionManager {
    private cache: transactions.ITransactionRowProto[] | null = null;
    private companyId: string | null = null;

    constructor() {
        this.cache = [];
        this.companyId = null;
    }

    async init(companyId: string) {
        this.companyId = companyId;
        this.cache = [];

        await this.fetchTransactions();
    }

    getTransactions(forceRefresh: boolean = false): transactions.ITransactionRowProto[] {
        if (this.cache && !forceRefresh) {
            return this.cache;
        }

        this.fetchTransactions();
        return this.cache || [];
    }


    removeLastTransation() {
        //TODO
    }

    async fetchTransactions() {
        this.cache = [];

        const response = await fetch(`/api/companies/${this.companyId}/transactions/file`);
        if (!response.ok) {
            throw new Error(`Failed to fetch transactions: ${response.statusText}`);
        }
        const buffer = await response.arrayBuffer();
        const payload = new Uint8Array(buffer);

        const decoded = transactions.TransactionTableProto.decode(payload);
        this.cache = decoded.rows || [];
    }

}

class TransactionPage extends PanelHandler {
    private transactionManager: TransactionManager;

    constructor(transactionManager: TransactionManager) {
        super('transactions-panel');
        this.transactionManager = transactionManager;
    }

    async init(): Promise<void> {
        await super.init();
    }

    async refresh(): Promise<void> { }
}