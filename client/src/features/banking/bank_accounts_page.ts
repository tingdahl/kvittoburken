import { PanelHandler } from "@tingdahl/tsutils/ui";
import { BankingManager } from "./banking_manager.js";
import { AccountingManager } from "../accounting/accounting_manager.js";
import { CompanyManager } from "../company/company_manager.js";
import { banking, accounting } from "../../proto/compiled_proto.js";
import { I18n } from "../../core/i18n.js";
import { HTTP_EVENT_CLICK } from "../../core/common.js";
import { isReadOnlyMode, applyReadOnlyControlState } from "../../core/read_only.js";

const bankAccountsPanelId = 'bank-accounts-panel';
const MIN_BANKING_ACCOUNT_NUMBER = 1900;
const MAX_BANKING_ACCOUNT_NUMBER = 1999;

export class BankAccountsPage extends PanelHandler {
    private bankingManager: BankingManager;
    private accountingManager: AccountingManager;
    private companyManager: CompanyManager;
    private accountsList: banking.IBankAccountProto[] = [];
    private chartOfAccountsList: accounting.IAccountProto[] = [];
    private isEditing: boolean = false;
    private editingAccountId: number = -1;

    constructor(
        bankingManager: BankingManager,
        accountingManager: AccountingManager,
        companyManager: CompanyManager
    ) {
        super(bankAccountsPanelId);
        this.bankingManager = bankingManager;
        this.accountingManager = accountingManager;
        this.companyManager = companyManager;
    }

    async init(): Promise<void> {
        await super.init();

        const addBtn = document.getElementById('add-bank-account-button');
        if (addBtn) {
            addBtn.addEventListener(HTTP_EVENT_CLICK, () => this.openAddModal());
        }

        const closeBtn = document.getElementById('bank-account-modal-close-button');
        if (closeBtn) {
            closeBtn.addEventListener(HTTP_EVENT_CLICK, () => this.closeModal());
        }

        const cancelBtn = document.getElementById('bank-account-modal-cancel-button');
        if (cancelBtn) {
            cancelBtn.addEventListener(HTTP_EVENT_CLICK, () => this.closeModal());
        }

        const saveBtn = document.getElementById('bank-account-modal-save-button');
        if (saveBtn) {
            saveBtn.addEventListener(HTTP_EVENT_CLICK, () => this.saveAccountClicked());
        }
    }

    async refresh(): Promise<void> {
        try {
            const [bankAccounts, chartAccounts] = await Promise.all([
                this.bankingManager.getAccounts(),
                this.accountingManager.getAccounts(),
            ]);
            this.accountsList = Array.isArray(bankAccounts) ? [...bankAccounts] : [];
            this.chartOfAccountsList = Array.isArray(chartAccounts) ? [...chartAccounts] : [];
            this.chartOfAccountsList.sort((a, b) => (a.number || 0) - (b.number || 0));

            this.populateAccountingDropdown();
            this.renderTable();
            this.applyReadOnlyState();
        } catch (error) {
            console.error("Error refreshing bank accounts:", error);
        }
    }

    private isReadOnly(): boolean {
        return isReadOnlyMode(this.companyManager.getCompanyId?.() ?? undefined);
    }

    private applyReadOnlyState(): void {
        const panel = document.getElementById(bankAccountsPanelId);
        if (panel) {
            applyReadOnlyControlState(panel, this.isReadOnly());
        }
    }

    private populateAccountingDropdown(): void {
        const select = document.getElementById('bank-account-modal-accounting-select') as HTMLSelectElement | null;
        if (!select) return;

        select.innerHTML = '';

        const defaultOption = document.createElement('option');
        defaultOption.value = '0';
        defaultOption.textContent = `-- ${I18n.t('SELECT_LINKED_ACCOUNT')} --`;
        select.appendChild(defaultOption);

        this.chartOfAccountsList
            .filter(acc => acc.number && acc.number >= MIN_BANKING_ACCOUNT_NUMBER && acc.number <= MAX_BANKING_ACCOUNT_NUMBER)
            .forEach(acc => {
                const opt = document.createElement('option');
                opt.value = acc.number!.toString();
                opt.textContent = `${acc.number} - ${acc.name || ''}`;
                select.appendChild(opt);
            });
    }

    private getAccountingAccountLabel(accountNumber: number | null | undefined): string {
        if (!accountNumber) return I18n.t('NO_LINKED_ACCOUNT');
        const match = this.chartOfAccountsList.find(a => a.number === accountNumber);
        if (match) {
            return `${match.number} - ${match.name || ''}`;
        }
        return accountNumber.toString();
    }

    private renderTable(): void {
        const tableBody = document.getElementById('bank-accounts-table-body') as HTMLTableSectionElement | null;
        if (!tableBody) return;
        tableBody.innerHTML = '';

        if (this.accountsList.length === 0) {
            const row = tableBody.insertRow();
            const cell = row.insertCell();
            cell.colSpan = 3;
            cell.className = 'text-center text-muted';
            cell.style.padding = '24px';
            cell.textContent = I18n.t('NO_BANK_ACCOUNTS');
            return;
        }

        this.accountsList.forEach(account => {
            const row = tableBody.insertRow();

            // Account Name
            const nameCell = row.insertCell();
            nameCell.textContent = account.accountName || '';
            nameCell.style.fontWeight = '600';

            // Linked Accounting Account
            const accountingCell = row.insertCell();
            accountingCell.textContent = this.getAccountingAccountLabel(account.accountingAccountNumber);
            if (account.accountingAccountNumber) {
                accountingCell.style.fontWeight = '500';
            }

            // Actions
            const actionsCell = row.insertCell();
            const actionsContainer = document.createElement('div');
            actionsContainer.className = 'account-actions';

            // Edit button
            const editBtn = document.createElement('button');
            editBtn.type = 'button';
            editBtn.className = 'account-action-btn';
            editBtn.dataset.writeAction = 'true';
            editBtn.title = I18n.t('EDIT_BANK_ACCOUNT');
            editBtn.textContent = '✏️ ' + I18n.t('EDIT');
            editBtn.addEventListener(HTTP_EVENT_CLICK, () => this.openEditModal(account));
            actionsContainer.appendChild(editBtn);

            // Delete button
            const deleteBtn = document.createElement('button');
            deleteBtn.type = 'button';
            deleteBtn.className = 'account-action-btn';
            deleteBtn.dataset.writeAction = 'true';
            deleteBtn.title = I18n.t('DELETE_BANK_ACCOUNT');
            deleteBtn.textContent = '🗑️ ' + I18n.t('DELETE');
            deleteBtn.addEventListener(HTTP_EVENT_CLICK, () => this.deleteAccountClicked(account));
            actionsContainer.appendChild(deleteBtn);

            actionsCell.appendChild(actionsContainer);
        });
        this.applyReadOnlyState();
    }

    private openAddModal(): void {
        if (this.isReadOnly()) return;
        this.isEditing = false;
        this.editingAccountId = -1;

        const modal = document.getElementById('bank-account-modal');
        const titleEl = document.getElementById('bank-account-modal-title');
        const bankInput = document.getElementById('bank-account-modal-bank-input') as HTMLInputElement | null;
        const nameInput = document.getElementById('bank-account-modal-name-input') as HTMLInputElement | null;
        const clearingInput = document.getElementById('bank-account-modal-clearing-input') as HTMLInputElement | null;
        const numInput = document.getElementById('bank-account-modal-number-input') as HTMLInputElement | null;
        const ibanInput = document.getElementById('bank-account-modal-iban-input') as HTMLInputElement | null;
        const bicInput = document.getElementById('bank-account-modal-bic-input') as HTMLInputElement | null;
        const accountingSelect = document.getElementById('bank-account-modal-accounting-select') as HTMLSelectElement | null;
        const statusEl = document.getElementById('bank-account-modal-status');

        if (titleEl) titleEl.textContent = I18n.t('ADD_BANK_ACCOUNT');
        if (bankInput) bankInput.value = '';
        if (nameInput) nameInput.value = '';
        if (clearingInput) clearingInput.value = '';
        if (numInput) numInput.value = '';
        if (ibanInput) ibanInput.value = '';
        if (bicInput) bicInput.value = '';
        if (accountingSelect) accountingSelect.value = '0';
        if (statusEl) {
            statusEl.textContent = '';
            statusEl.className = 'settings-status';
        }

        if (modal) modal.style.display = 'flex';
    }

    private openEditModal(account: banking.IBankAccountProto): void {
        if (this.isReadOnly()) return;
        this.isEditing = true;
        this.editingAccountId = account.accountId ?? -1;

        const modal = document.getElementById('bank-account-modal');
        const titleEl = document.getElementById('bank-account-modal-title');
        const bankInput = document.getElementById('bank-account-modal-bank-input') as HTMLInputElement | null;
        const nameInput = document.getElementById('bank-account-modal-name-input') as HTMLInputElement | null;
        const clearingInput = document.getElementById('bank-account-modal-clearing-input') as HTMLInputElement | null;
        const numInput = document.getElementById('bank-account-modal-number-input') as HTMLInputElement | null;
        const ibanInput = document.getElementById('bank-account-modal-iban-input') as HTMLInputElement | null;
        const bicInput = document.getElementById('bank-account-modal-bic-input') as HTMLInputElement | null;
        const accountingSelect = document.getElementById('bank-account-modal-accounting-select') as HTMLSelectElement | null;
        const statusEl = document.getElementById('bank-account-modal-status');

        if (titleEl) titleEl.textContent = I18n.t('EDIT_BANK_ACCOUNT');
        if (bankInput) bankInput.value = account.bankName || '';
        if (nameInput) nameInput.value = account.accountName || '';
        if (clearingInput) clearingInput.value = account.clearingNumber || '';
        if (numInput) numInput.value = account.accountNumber || '';
        if (ibanInput) ibanInput.value = account.iban || '';
        if (bicInput) bicInput.value = account.bic || '';
        if (accountingSelect) {
            accountingSelect.value = (account.accountingAccountNumber || 0).toString();
        }
        if (statusEl) {
            statusEl.textContent = '';
            statusEl.className = 'settings-status';
        }

        if (modal) modal.style.display = 'flex';
    }

    private closeModal(): void {
        const modal = document.getElementById('bank-account-modal');
        if (modal) modal.style.display = 'none';
    }

    private async saveAccountClicked(): Promise<void> {
        if (this.isReadOnly()) return;
        const bankInput = document.getElementById('bank-account-modal-bank-input') as HTMLInputElement | null;
        const nameInput = document.getElementById('bank-account-modal-name-input') as HTMLInputElement | null;
        const clearingInput = document.getElementById('bank-account-modal-clearing-input') as HTMLInputElement | null;
        const numInput = document.getElementById('bank-account-modal-number-input') as HTMLInputElement | null;
        const ibanInput = document.getElementById('bank-account-modal-iban-input') as HTMLInputElement | null;
        const bicInput = document.getElementById('bank-account-modal-bic-input') as HTMLInputElement | null;
        const accountingSelect = document.getElementById('bank-account-modal-accounting-select') as HTMLSelectElement | null;
        const statusEl = document.getElementById('bank-account-modal-status');

        if (statusEl) {
            statusEl.textContent = '';
            statusEl.className = 'settings-status';
        }

        const bankName = (bankInput?.value || '').trim();
        const accountName = (nameInput?.value || '').trim();
        const clearingNumber = (clearingInput?.value || '').trim();
        const accountNumber = (numInput?.value || '').trim();
        const iban = (ibanInput?.value || '').trim();
        const bic = (bicInput?.value || '').trim();
        const accountingAccountNumber = parseInt(accountingSelect?.value || '0', 10);

        if (!accountName) {
            if (statusEl) {
                statusEl.textContent = I18n.t('ERROR_ACCOUNT_NAME_REQUIRED');
                statusEl.className = 'settings-status status-error';
            }
            return;
        }

        if (!accountingAccountNumber || accountingAccountNumber <= 0) {
            if (statusEl) {
                statusEl.textContent = I18n.t('ERROR_LINKED_ACCOUNT_REQUIRED');
                statusEl.className = 'settings-status status-error';
            }
            return;
        }

        const companyCurrency = this.companyManager.getCurrency();

        try {
            if (this.isEditing) {
                const updatePayload: banking.IUpdateBankAccountRequestProto = {
                    bankName,
                    accountName,
                    clearingNumber,
                    accountNumber,
                    iban,
                    bic,
                    currency: companyCurrency,
                    accountingAccountNumber: accountingAccountNumber > 0 ? accountingAccountNumber : 0,
                };
                await this.bankingManager.updateAccount(this.editingAccountId, updatePayload);
            } else {
                const createPayload: banking.ICreateBankAccountRequestProto = {
                    bankName,
                    accountName,
                    clearingNumber,
                    accountNumber,
                    iban,
                    bic,
                    currency: companyCurrency,
                    accountingAccountNumber: accountingAccountNumber > 0 ? accountingAccountNumber : 0,
                };
                await this.bankingManager.createAccount(createPayload);
            }

            this.closeModal();
            await this.refresh();
        } catch (error: any) {
            console.error("Error saving bank account:", error);
            if (statusEl) {
                statusEl.textContent = error.message || I18n.t('ERROR_SAVE_FAILED');
                statusEl.className = 'settings-status status-error';
            }
        }
    }

    private async deleteAccountClicked(account: banking.IBankAccountProto): Promise<void> {
        if (this.isReadOnly()) return;
        if (account.accountId == null) return;
        const details: string[] = [];
        if (account.bankName) details.push(account.bankName);
        if (account.accountName) details.push(account.accountName);
        if (account.accountNumber || account.iban) {
            details.push(account.accountNumber || account.iban || '');
        }
        const accountDisplay = details.join(' - ') || account.accountName || '';
        const confirmMsg = `${I18n.t('CONFIRM_DELETE_BANK_ACCOUNT')}\n\n${accountDisplay}`;
        if (!confirm(confirmMsg)) {
            return;
        }

        try {
            await this.bankingManager.deleteAccount(account.accountId);
            await this.refresh();
        } catch (error: any) {
            console.error("Error deleting bank account:", error);
            alert(error.message || I18n.t('ERROR_DELETE_FAILED'));
        }
    }
}
