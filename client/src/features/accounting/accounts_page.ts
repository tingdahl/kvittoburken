import { PanelHandler } from "../../core/pagemanager.js";
import { AccountingManager } from "./accounting_manager.js";

const chartOfAccountsPanelId = 'chart-of-accounts-panel';

export class ChartOfAccountsPage extends PanelHandler {
    private accountingManager: AccountingManager;

    constructor(accountingManager: AccountingManager) {
        super(chartOfAccountsPanelId);
        this.accountingManager = accountingManager;
    }

    init(): Promise<void> {
        return Promise.resolve();
    }

    async refresh(): Promise<void> {
        const tableBody = document.getElementById('chart-of-accounts-body') as HTMLTableSectionElement;
        tableBody.innerHTML = '';

        const accounts = await this.accountingManager.getAccounts();
        if (!accounts || !Array.isArray(accounts)) {
            return;
        }

        accounts.forEach(account => {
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
