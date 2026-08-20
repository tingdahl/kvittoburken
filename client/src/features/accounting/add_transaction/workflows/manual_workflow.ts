import { ChartOfAccounts } from "../../accounts_manager.js";
import { I18n } from "../../../../core/i18n.js";
import { TransactionDraft, AccountMutation } from "../transaction_draft.js";
import { TransactionWorkflow, ValidationResult } from "./workflow.js";
import { AccountCombobox, AccountItem } from "../account_combobox.js";

export class ManualWorkflow implements TransactionWorkflow {
    readonly id = 'manual';
    readonly titleKey = 'MANUAL_ENTRY';
    readonly descriptionKey = 'MANUAL_ENTRY_DESC';

    private chartOfAccounts: ChartOfAccounts;
    private container: HTMLElement | null = null;
    private draft: TransactionDraft | null = null;
    private onDraftChange: (() => void) | null = null;
    private accounts: AccountItem[] = [];
    private accountsLoaded: boolean = false;
    private comboboxes: AccountCombobox[] = [];

    constructor(chartOfAccounts: ChartOfAccounts) {
        this.chartOfAccounts = chartOfAccounts;
    }

    async mount(
        container: HTMLElement,
        draft: TransactionDraft,
        onDraftChange: () => void
    ): Promise<void> {
        this.container = container;
        this.draft = draft;
        this.onDraftChange = onDraftChange;

        if (!this.accountsLoaded) {
            await this.loadAccounts();
        }

        this.render();
    }

    unmount(): void {
        this.comboboxes.forEach(cb => cb.destroy());
        this.comboboxes = [];
        if (this.container) {
            this.container.innerHTML = '';
        }
        this.container = null;
        this.draft = null;
        this.onDraftChange = null;
    }

    reset(): void {
        if (this.draft) {
            this.draft.reset();
        }
        if (this.container) {
            this.render();
        }
    }

    validate(): ValidationResult {
        if (!this.draft) {
            return { valid: false, error: I18n.t('ERROR_INVALID_TRANSACTION') };
        }

        if (!this.draft.date || this.draft.getDateId() === 0) {
            return { valid: false, error: I18n.t('ERROR_DATE_REQUIRED') };
        }

        if (!this.draft.description || this.draft.description.trim() === '') {
            return { valid: false, error: I18n.t('ERROR_DESCRIPTION_REQUIRED') };
        }

        if (this.draft.mutations.length < 2) {
            return { valid: false, error: I18n.t('ERROR_MIN_ROWS_REQUIRED') };
        }

        for (let i = 0; i < this.draft.mutations.length; i++) {
            const m = this.draft.mutations[i];
            const rowNumber = i + 1;

            if (!m.accountNumber) {
                return { valid: false, error: `${I18n.t('ROW')} ${rowNumber}: ${I18n.t('ERROR_ACCOUNT_REQUIRED')}` };
            }

            if ((m.debit <= 0 && m.credit <= 0) || (m.debit > 0 && m.credit > 0)) {
                return { valid: false, error: `${I18n.t('ROW')} ${rowNumber}: ${I18n.t('ERROR_AMOUNT_REQUIRED')}` };
            }
        }

        if (!this.draft.isBalanced) {
            return { valid: false, error: I18n.t('ERROR_NOT_BALANCED') };
        }

        return { valid: true };
    }

    private async loadAccounts(): Promise<void> {
        try {
            const accountsProto = await this.chartOfAccounts.getAccounts();
            const list = accountsProto.accounts || [];
            this.accounts = list
                .filter(a => a.number !== null && a.number !== undefined && !a.disabled)
                .map(a => ({
                    number: a.number!,
                    name: a.name || `Konto ${a.number}`,
                    description: a.description || ''
                }))
                .sort((a, b) => a.number - b.number);
            this.accountsLoaded = true;
        } catch (e) {
            console.error("Failed to load chart of accounts:", e);
            this.accounts = [];
        }
    }

    private render(): void {
        if (!this.container || !this.draft) return;

        this.container.innerHTML = `
            <div class="transaction-workflow-form">
                <div class="transaction-meta-grid">
                    <div class="form-group">
                        <label for="manual-tx-date" data-i18n="TRANSACTION_DATE">${I18n.t('TRANSACTION_DATE')}</label>
                        <input type="date" id="manual-tx-date" class="form-input" value="${this.draft.date}" />
                    </div>
                    <div class="form-group flex-grow">
                        <label for="manual-tx-desc" data-i18n="TRANSACTION_DESCRIPTION">${I18n.t('TRANSACTION_DESCRIPTION')}</label>
                        <input type="text" id="manual-tx-desc" class="form-input" placeholder="${I18n.t('TRANSACTION_DESCRIPTION_PLACEHOLDER')}" value="${this.draft.description}" />
                    </div>
                </div>

                <div class="transaction-mutations-section">
                    <table class="transaction-mutations-table">
                        <thead>
                            <tr>
                                <th style="width: 45%;" data-i18n="ACCOUNT">${I18n.t('ACCOUNT')}</th>
                                <th style="width: 25%; text-align: right;" data-i18n="DEBIT">${I18n.t('DEBIT')}</th>
                                <th style="width: 25%; text-align: right;" data-i18n="CREDIT">${I18n.t('CREDIT')}</th>
                                <th style="width: 5%; text-align: center;"></th>
                            </tr>
                        </thead>
                        <tbody id="manual-mutations-body"></tbody>
                    </table>

                    <div class="mutations-action-bar">
                        <button type="button" id="manual-add-row-btn" class="btn btn-secondary btn-sm">
                            <span class="btn-icon">+</span> <span data-i18n="ADD_ROW">${I18n.t('ADD_ROW')}</span>
                        </button>
                    </div>
                </div>
            </div>
        `;

        this.attachMetaListeners();
        this.renderMutationRows();
    }

    private attachMetaListeners(): void {
        if (!this.container || !this.draft) return;

        const dateInput = this.container.querySelector('#manual-tx-date') as HTMLInputElement;
        const descInput = this.container.querySelector('#manual-tx-desc') as HTMLInputElement;
        const addRowBtn = this.container.querySelector('#manual-add-row-btn') as HTMLButtonElement;

        if (dateInput) {
            dateInput.addEventListener('change', () => {
                if (this.draft) {
                    this.draft.date = dateInput.value;
                    this.notifyChange();
                }
            });
        }

        if (descInput) {
            descInput.addEventListener('input', () => {
                if (this.draft) {
                    this.draft.description = descInput.value;
                    this.notifyChange();
                }
            });
        }

        if (addRowBtn) {
            addRowBtn.addEventListener('click', () => {
                this.addNewRowWithAutoBalance();
            });
        }
    }

    private addNewRowWithAutoBalance(): void {
        if (!this.draft) return;

        let suggestedDebit = 0;
        let suggestedCredit = 0;

        // Auto-balance suggestion based on difference
        const diff = this.draft.balanceDiff;
        if (diff > 0) {
            // Debit > Credit -> suggest credit to balance
            suggestedCredit = diff;
        } else if (diff < 0) {
            // Credit > Debit -> suggest debit to balance
            suggestedDebit = -diff;
        }

        const newMutation: AccountMutation = {
            id: crypto.randomUUID(),
            accountNumber: null,
            debit: suggestedDebit,
            credit: suggestedCredit
        };

        this.draft.mutations.push(newMutation);
        this.renderMutationRows();
        this.notifyChange();
    }

    private renderMutationRows(): void {
        if (!this.container || !this.draft) return;

        this.comboboxes.forEach(cb => cb.destroy());
        this.comboboxes = [];

        const tbody = this.container.querySelector('#manual-mutations-body') as HTMLTableSectionElement;
        if (!tbody) return;

        tbody.innerHTML = '';

        this.draft.mutations.forEach((mutation, index) => {
            const row = document.createElement('tr');
            row.className = 'mutation-row';
            row.dataset.mutationId = mutation.id;

            // 1. Account combobox selection cell
            const accountCell = document.createElement('td');
            const combobox = new AccountCombobox(
                accountCell,
                this.accounts,
                mutation.accountNumber,
                (accountNumber) => {
                    mutation.accountNumber = accountNumber;
                    this.notifyChange();
                }
            );
            this.comboboxes.push(combobox);
            row.appendChild(accountCell);


            // 2. Debit input cell
            const debitCell = document.createElement('td');
            const debitInput = document.createElement('input');
            debitInput.type = 'text';
            debitInput.className = 'form-input mutation-amount-input text-right';
            debitInput.placeholder = '0,00';
            debitInput.value = mutation.debit > 0 ? this.formatOren(mutation.debit) : '';

            debitInput.addEventListener('focus', () => {
                if (mutation.debit === 0 && mutation.credit === 0 && this.draft) {
                    const diff = this.draft.balanceDiff;
                    if (diff < 0) {
                        // Needs debit
                        debitInput.value = this.formatOren(-diff);
                        mutation.debit = -diff;
                        this.notifyChange();
                    }
                }
            });

            debitInput.addEventListener('input', () => {
                const parsed = this.parseOren(debitInput.value);
                mutation.debit = parsed;
                if (parsed > 0) {
                    mutation.credit = 0;
                    creditInput.value = '';
                }
                this.notifyChange();
            });
            debitCell.appendChild(debitInput);
            row.appendChild(debitCell);

            // 3. Credit input cell
            const creditCell = document.createElement('td');
            const creditInput = document.createElement('input');
            creditInput.type = 'text';
            creditInput.className = 'form-input mutation-amount-input text-right';
            creditInput.placeholder = '0,00';
            creditInput.value = mutation.credit > 0 ? this.formatOren(mutation.credit) : '';

            creditInput.addEventListener('focus', () => {
                if (mutation.credit === 0 && mutation.debit === 0 && this.draft) {
                    const diff = this.draft.balanceDiff;
                    if (diff > 0) {
                        // Needs credit
                        creditInput.value = this.formatOren(diff);
                        mutation.credit = diff;
                        this.notifyChange();
                    }
                }
            });

            creditInput.addEventListener('input', () => {
                const parsed = this.parseOren(creditInput.value);
                mutation.credit = parsed;
                if (parsed > 0) {
                    mutation.debit = 0;
                    debitInput.value = '';
                }
                this.notifyChange();
            });
            creditCell.appendChild(creditInput);
            row.appendChild(creditCell);

            // 4. Action delete cell
            const actionCell = document.createElement('td');
            actionCell.className = 'text-center';
            const deleteBtn = document.createElement('button');
            deleteBtn.type = 'button';
            deleteBtn.className = 'btn-icon-danger';
            deleteBtn.innerHTML = '&times;';
            deleteBtn.title = I18n.t('DELETE_ROW');
            deleteBtn.disabled = (this.draft?.mutations.length || 0) <= 2;

            deleteBtn.addEventListener('click', () => {
                if (!this.draft || this.draft.mutations.length <= 2) return;
                this.draft.mutations.splice(index, 1);
                this.renderMutationRows();
                this.notifyChange();
            });
            actionCell.appendChild(deleteBtn);
            row.appendChild(actionCell);

            tbody.appendChild(row);
        });
    }

    private formatOren(oren: number): string {
        if (!oren || isNaN(oren)) return '';
        const kronor = (oren / 100).toFixed(2);
        return kronor.replace('.', ',');
    }

    private parseOren(valStr: string): number {
        if (!valStr) return 0;
        const normalized = valStr.replace(/\s/g, '').replace(',', '.');
        const num = parseFloat(normalized);
        if (isNaN(num) || num <= 0) return 0;
        return Math.round(num * 100);
    }

    private notifyChange(): void {
        if (this.onDraftChange) {
            this.onDraftChange();
        }
    }
}
