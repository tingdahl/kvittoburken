import { PanelHandler } from "../../core/pagemanager.js";
import { CompanyManager } from "../company/company_manager.js";
import { ChartOfAccounts } from "./accounts_manager.js";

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
        return Promise.resolve();
    }

    async refresh(): Promise<void> {
        const tableBody = document.getElementById('chart-of-accounts-body') as HTMLTableSectionElement;
        tableBody.innerHTML = '';

        this.chartOfAccounts = this.companyManager.getChartOfAccounts();
        if (!this.chartOfAccounts) {
            return;
        }

        const accounts = await this.chartOfAccounts.getAccounts();
        if (!accounts || !accounts.accounts) {
            return;
        }

        accounts.accounts.forEach(account => {
            const row = tableBody.insertRow();
            const numberCell = row.insertCell();
            const nameCell = row.insertCell();
            const descriptionCell = row.insertCell();

            numberCell.textContent = account.number ? account.number.toString() : '';
            nameCell.textContent = account.name || '';
            descriptionCell.textContent = account.description || '';
        });
    }
}
