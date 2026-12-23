import { PanelHandler } from "@tingdahl/tsutils/ui";
import { AccountingManager } from "./accounting_manager.js";
import { accounting } from "../../proto/compiled_proto.js";
import { I18n } from "../../core/i18n.js";
import { HTTP_EVENT_CLICK } from "../../core/common.js";
import { isReadOnlyMode, applyReadOnlyControlState } from "../../core/read_only.js";

const chartOfAccountsPanelId = 'chart-of-accounts-panel';

export class ChartOfAccountsPage extends PanelHandler {
    private accountingManager: AccountingManager;
    private accountsList: accounting.IAccountProto[] = [];
    private filterQuery: string = '';
    private isEditing: boolean = false;
    private editingAccountNumber: number = 0;

    constructor(accountingManager: AccountingManager) {
        super(chartOfAccountsPanelId);
        this.accountingManager = accountingManager;
    }

    async init(): Promise<void> {
        await super.init();

        const addBtn = document.getElementById('add-account-button');
        if (addBtn) {
            addBtn.addEventListener(HTTP_EVENT_CLICK, () => this.openAddModal());
        }

        const filterInput = document.getElementById('accounts-filter-input') as HTMLInputElement | null;
        if (filterInput) {
            filterInput.addEventListener('input', (e) => {
                this.filterQuery = (e.target as HTMLInputElement).value.toLowerCase().trim();
                this.renderTable();
            });
        }

        const closeBtn = document.getElementById('account-modal-close-button');
        if (closeBtn) {
            closeBtn.addEventListener(HTTP_EVENT_CLICK, () => this.closeModal());
        }

        const cancelBtn = document.getElementById('account-modal-cancel-button');
        if (cancelBtn) {
            cancelBtn.addEventListener(HTTP_EVENT_CLICK, () => this.closeModal());
        }

        const saveBtn = document.getElementById('account-modal-save-button');
        if (saveBtn) {
            saveBtn.addEventListener(HTTP_EVENT_CLICK, () => this.saveAccountClicked());
        }
    }

    async refresh(): Promise<void> {
        try {
            const accounts = await this.accountingManager.getAccounts();
            this.accountsList = Array.isArray(accounts) ? [...accounts] : [];
            this.accountsList.sort((a, b) => (a.number || 0) - (b.number || 0));
            this.renderTable();
            this.applyReadOnlyState();
        } catch (error) {
            console.error("Error refreshing chart of accounts:", error);
        }
    }

    private isReadOnly(): boolean {
        return isReadOnlyMode(this.accountingManager.companyManager?.getCompanyId?.() ?? undefined);
    }

    private applyReadOnlyState(): void {
        const panel = document.getElementById(chartOfAccountsPanelId);
        if (panel) {
            applyReadOnlyControlState(panel, this.isReadOnly());
        }
    }

    private renderTable(): void {
        const tableBody = document.getElementById('chart-of-accounts-body') as HTMLTableSectionElement | null;
        if (!tableBody) return;
        tableBody.innerHTML = '';

        const filteredAccounts = this.accountsList.filter(acc => {
            if (!this.filterQuery) return true;
            const numStr = (acc.number || '').toString();
            const nameStr = (acc.name || '').toLowerCase();
            const descStr = (acc.description || '').toLowerCase();
            return numStr.includes(this.filterQuery) || nameStr.includes(this.filterQuery) || descStr.includes(this.filterQuery);
        });

        filteredAccounts.forEach(account => {
            const row = tableBody.insertRow();

            // Number
            const numberCell = row.insertCell();
            numberCell.textContent = account.number ? account.number.toString() : '';
            numberCell.style.fontWeight = '600';

            // Name
            const nameCell = row.insertCell();
            nameCell.textContent = account.name || '';

            // Description
            const descriptionCell = row.insertCell();
            descriptionCell.textContent = account.description || '';

            // Type
            const typeCell = row.insertCell();
            const badge = document.createElement('span');
            badge.className = `account-badge ${account.standardAccount ? 'standard' : 'custom'}`;
            badge.textContent = account.standardAccount ? I18n.t('STANDARD_ACCOUNT') : I18n.t('CUSTOM_ACCOUNT');
            typeCell.appendChild(badge);

            // Actions
            const actionsCell = row.insertCell();
            const actionsContainer = document.createElement('div');
            actionsContainer.className = 'account-actions';

            // Edit button
            const editBtn = document.createElement('button');
            editBtn.type = 'button';
            editBtn.className = 'account-action-btn';
            editBtn.dataset.writeAction = 'true';
            editBtn.title = I18n.t('EDIT_ACCOUNT');
            editBtn.textContent = '✏️ ' + I18n.t('EDIT');
            editBtn.addEventListener(HTTP_EVENT_CLICK, () => this.openEditModal(account));
            actionsContainer.appendChild(editBtn);

            // Delete button
            const deleteBtn = document.createElement('button');
            deleteBtn.type = 'button';
            deleteBtn.className = 'account-action-btn';
            deleteBtn.dataset.writeAction = 'true';
            deleteBtn.textContent = '🗑️ ' + I18n.t('DELETE');

            if (account.standardAccount) {
                deleteBtn.disabled = true;
                deleteBtn.title = I18n.t('CANNOT_DELETE_STANDARD_ACCOUNT');
            } else {
                deleteBtn.title = I18n.t('DELETE_ACCOUNT');
                deleteBtn.addEventListener(HTTP_EVENT_CLICK, () => this.deleteAccountClicked(account));
            }
            actionsContainer.appendChild(deleteBtn);

            actionsCell.appendChild(actionsContainer);
        });
        this.applyReadOnlyState();
    }

    private openAddModal(): void {
        if (this.isReadOnly()) return;
        this.isEditing = false;
        this.editingAccountNumber = 0;

        const modal = document.getElementById('account-modal');
        const titleEl = document.getElementById('account-modal-title');
        const numInput = document.getElementById('account-modal-number-input') as HTMLInputElement | null;
        const nameInput = document.getElementById('account-modal-name-input') as HTMLInputElement | null;
        const descInput = document.getElementById('account-modal-description-input') as HTMLInputElement | null;
        const statusEl = document.getElementById('account-modal-status');

        if (titleEl) titleEl.textContent = I18n.t('ADD_ACCOUNT');
        if (numInput) {
            numInput.value = '';
            numInput.disabled = false;
        }
        if (nameInput) nameInput.value = '';
        if (descInput) descInput.value = '';
        if (statusEl) {
            statusEl.textContent = '';
            statusEl.className = 'settings-status';
        }

        if (modal) modal.style.display = 'flex';
    }

    private openEditModal(account: accounting.IAccountProto): void {
        if (this.isReadOnly()) return;
        this.isEditing = true;
        this.editingAccountNumber = account.number || 0;

        const modal = document.getElementById('account-modal');
        const titleEl = document.getElementById('account-modal-title');
        const numInput = document.getElementById('account-modal-number-input') as HTMLInputElement | null;
        const nameInput = document.getElementById('account-modal-name-input') as HTMLInputElement | null;
        const descInput = document.getElementById('account-modal-description-input') as HTMLInputElement | null;
        const statusEl = document.getElementById('account-modal-status');

        if (titleEl) titleEl.textContent = I18n.t('EDIT_ACCOUNT');
        if (numInput) {
            numInput.value = (account.number || '').toString();
            numInput.disabled = true; // Account number cannot be changed once created
        }
        if (nameInput) nameInput.value = account.name || '';
        if (descInput) descInput.value = account.description || '';
        if (statusEl) {
            statusEl.textContent = '';
            statusEl.className = 'settings-status';
        }

        if (modal) modal.style.display = 'flex';
    }

    private closeModal(): void {
        const modal = document.getElementById('account-modal');
        if (modal) modal.style.display = 'none';
    }

    private async saveAccountClicked(): Promise<void> {
        if (this.isReadOnly()) return;
        const numInput = document.getElementById('account-modal-number-input') as HTMLInputElement | null;
        const nameInput = document.getElementById('account-modal-name-input') as HTMLInputElement | null;
        const descInput = document.getElementById('account-modal-description-input') as HTMLInputElement | null;
        const statusEl = document.getElementById('account-modal-status');

        if (statusEl) {
            statusEl.textContent = '';
            statusEl.className = 'settings-status';
        }

        const accountNumber = this.isEditing ? this.editingAccountNumber : parseInt(numInput?.value || '0', 10);
        const name = (nameInput?.value || '').trim();
        const description = (descInput?.value || '').trim();

        if (!accountNumber || isNaN(accountNumber) || accountNumber < 1000 || accountNumber > 9999) {
            if (statusEl) {
                statusEl.textContent = I18n.t('ERROR_ACCOUNT_NUMBER_INVALID');
                statusEl.className = 'settings-status status-error';
            }
            return;
        }

        if (!name) {
            if (statusEl) {
                statusEl.textContent = I18n.t('ERROR_ACCOUNT_NAME_REQUIRED');
                statusEl.className = 'settings-status status-error';
            }
            return;
        }

        try {
            const existingAccount = this.accountsList.find(a => a.number === accountNumber);
            const accountToSave: accounting.IAccountProto = {
                number: accountNumber,
                name: name,
                description: description,
                standardAccount: existingAccount ? existingAccount.standardAccount : false
            };

            await this.accountingManager.setAccount(accountToSave);
            this.closeModal();
            await this.refresh();
        } catch (error: any) {
            console.error("Error saving account:", error);
            if (statusEl) {
                statusEl.textContent = error.message || I18n.t('ERROR_SAVE_FAILED');
                statusEl.className = 'settings-status status-error';
            }
        }
    }

    private async deleteAccountClicked(account: accounting.IAccountProto): Promise<void> {
        if (this.isReadOnly()) return;
        if (!account.number) return;
        const confirmMsg = `${I18n.t('CONFIRM_DELETE_ACCOUNT')}\n\n${account.number} - ${account.name || ''}`;
        if (!confirm(confirmMsg)) {
            return;
        }

        try {
            await this.accountingManager.deleteAccount(account.number);
            await this.refresh();
        } catch (error: any) {
            console.error("Error deleting account:", error);
            alert(error.message || I18n.t('ERROR_DELETE_FAILED'));
        }
    }
}

