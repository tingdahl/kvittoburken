import { PageManager, PanelHandler } from "./pagemanager.js";
import { CompanyManager } from "./company.js";
import { transactions } from "./compiled_proto.js";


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
        const response = await fetch(`/api/v1/companies/${this.companyManager.getCompanyId()}/accounts`);
        if (!response.ok) {
            throw new Error(`Failed to fetch accounts: ${response.statusText}`);
        }
        const data = await response.arrayBuffer();
        return transactions.AccountsTableProto.decode(new Uint8Array(data));
    }

}


const chartOfAccountsPanelId = 'chart-of-accounts-panel';

export class ChartOfAccountsPage extends PanelHandler {

    companyManager: CompanyManager;
    chartOfAccounts: ChartOfAccounts | null = null;

    constructor(companyManager: CompanyManager) {
        super(chartOfAccountsPanelId);
        this.companyManager = companyManager;
    }

    setChartOfAccounts(chartOfAccounts: ChartOfAccounts | null): void {
        this.chartOfAccounts = chartOfAccounts;
    }

    init(): Promise<void> {
        return super.init();
    }

    async refresh(): Promise<void> {
        await super.refresh();
        this.chartOfAccounts = this.companyManager.getChartOfAccounts();
        const tbody = document.getElementById('chart-of-accounts-body') as HTMLTableSectionElement;
        if (!tbody) {
            console.error("Could not find element #chart-of-accounts-body");
            return;
        }

        tbody.innerHTML = '';

        try {
            const data = await this.chartOfAccounts.getAccounts();
            const accounts = data.accounts || [];

            for (const account of accounts) {
                if (account.disabled) {
                    continue;
                }
                const row = document.createElement('tr');

                const numberCell = document.createElement('td');
                numberCell.textContent = account.number !== null && account.number !== undefined ? account.number.toString() : '';

                const nameCell = document.createElement('td');
                nameCell.textContent = account.name || '';

                const descCell = document.createElement('td');
                descCell.textContent = account.description || '';

                row.appendChild(numberCell);
                row.appendChild(nameCell);
                row.appendChild(descCell);

                tbody.appendChild(row);
            }
        } catch (error) {
            console.error("Error refreshing accounts:", error);
        }
    }
}