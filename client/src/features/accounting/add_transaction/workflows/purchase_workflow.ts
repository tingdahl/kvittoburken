import { AccountingManager } from "../../accounting_manager.js";
import { TransactionDraft, AccountMutation, AttachedBankTransaction } from "../transaction_draft.js";
import { TransactionWorkflow, ValidationResult, WorkflowContext } from "./workflow.js";
import { AccountCombobox, AccountItem } from "../account_combobox.js";
import { I18n } from "../../../../core/i18n.js";
import { dateStringFromDateNumber, getCurrencyString, escapeHtml } from "../../../../core/utils.js";
import { showUnassignedFilesModal } from "../../../files/unassigned_files_modal.js";
import { showAttachBankTransactionsModal, AttachedBankTxItem } from "../../../banking/attach_bank_transactions_modal.js";
import { thumbnailToDataUrl } from "../../../files/thumbnail_utils.js";
import { banking, files, companies } from "../../../../proto/compiled_proto.js";
import { HTTP_EVENT_CLICK, CLASS_HIDDEN, CLASS_DRAGOVER } from "../../../../core/common.js";
import { isReadOnlyMode, applyReadOnlyControlState } from "../../../../core/read_only.js";

export type SellerOrigin = 'se' | 'eu' | 'outside_eu';
export type EuPurchaseType = 'services' | 'goods' | 'foreign_vat';
export type OutsideEuPurchaseType = 'services' | 'goods';
export type PaymentMethodType = 'bank' | 'private' | 'cash' | 'supplier_invoice' | 'other';

const ACCOUNT_INGAENDE_MOMS = 2640;
const ACCOUNT_INGAENDE_MOMS_UTLAND = 2645;
const ACCOUNT_UTGAENDE_MOMS_EU_TJENST = 2614;
const ACCOUNT_UTGAENDE_MOMS_EU_VARA = 2614;
const ACCOUNT_UTGAENDE_MOMS_UTANFOR_EU_TJENST = 2624;

const ACCOUNT_DEFAULT_SE_EXPENSE = 5410; // Förbrukningsinventarier

const ACCOUNT_EU_GOODS_BASE = 4515; // Inköp av varor från annat EU-land, 25% (Ruta 20)
const ACCOUNT_EU_SERVICES_BASE = 4535; // Inköp av tjänster från annat EU-land, 25% (Ruta 21)
const ACCOUNT_OUTSIDE_EU_SERVICES_BASE = 4545; // Inköp av tjänster från land utanför EU, 25% (Ruta 22)
const ACCOUNT_REVERSE_VAT_ADJUSTMENT = 4598; // Justering, omvänd moms

const ACCOUNT_BANK_DEFAULT = 1930;
const ACCOUNT_PRIVATE_EXPENSE_CORPORATION = 2893;
const ACCOUNT_PRIVATE_EXPENSE_SOLE_PROPRIETOR = 2018;
const ACCOUNT_CASH = 1910;
const ACCOUNT_SUPPLIER_INVOICE = 2440;

export class PurchaseWorkflow implements TransactionWorkflow {
    readonly id = 'purchase';
    readonly titleKey = 'WORKFLOW_PURCHASE';
    readonly descriptionKey = 'WORKFLOW_PURCHASE_DESC';
    readonly categoryKey = 'WORKFLOW_CATEGORY_PURCHASES';
    readonly icon = '🛒';

    private accountingManager: AccountingManager;
    private container: HTMLElement | null = null;
    private draft: TransactionDraft | null = null;
    private onDraftChange: (() => void) | null = null;

    private accounts: AccountItem[] = [];
    public activePrivateExpenseAccounts: AccountItem[] = [];
    public bankAccounts: banking.IBankAccountProto[] = [];
    private lockedUntilDateId: number = 0;
    private isCompanyIncorporated: boolean = true;

    // Workflow Form State
    public sellerOrigin: SellerOrigin = 'se';
    public euType: EuPurchaseType = 'services';
    public outsideEuType: OutsideEuPurchaseType = 'services';
    public amountInclVatCents: number = 0; // Total amount incl. VAT (SE / EU foreign VAT)
    public amountExclVatCents: number = 0; // Invoice amount excl. VAT (EU / Outside EU reverse charge)
    public vatRate: number = 25; // 25, 12, 6, 0, or -1 for custom
    public customVatAmountCents: number = 0;
    public expenseAccountNumber: number | null = ACCOUNT_DEFAULT_SE_EXPENSE;
    public paymentMethod: PaymentMethodType = 'bank';
    public customPaymentAccountNumber: number | null = null;
    public selectedBankAccountId: number | null = null;
    public selectedPrivateAccountNumber: number | null = null;

    public isVatInclusiveMode(): boolean {
        if (this.sellerOrigin === 'se') {
            return true;
        }
        if (this.sellerOrigin === 'eu' && this.euType === 'foreign_vat') {
            return true;
        }
        return false;
    }

    public get grossAmountCents(): number {
        return this.isVatInclusiveMode() ? this.amountInclVatCents : this.amountExclVatCents;
    }

    public set grossAmountCents(val: number) {
        if (this.isVatInclusiveMode()) {
            this.amountInclVatCents = val;
        } else {
            this.amountExclVatCents = val;
        }
    }

    private expenseCombobox: AccountCombobox | null = null;
    private customPaymentCombobox: AccountCombobox | null = null;

    // Form element references
    private dateInput: HTMLInputElement | null = null;
    private supplierInput: HTMLInputElement | null = null;
    private amountInclVatInput: HTMLInputElement | null = null;
    private amountExclVatInput: HTMLInputElement | null = null;
    public grossAmountInput: HTMLInputElement | null = null;
    private customVatInput: HTMLInputElement | null = null;
    private attachmentsGalleryEl: HTMLElement | null = null;
    private bankTxGalleryEl: HTMLElement | null = null;
    private draftSummaryEl: HTMLElement | null = null;

    constructor(accountingManager: AccountingManager) {
        this.accountingManager = accountingManager;
    }

    initFromContext(context: WorkflowContext, draft: TransactionDraft): void {
        if (context.bankTransactions && context.bankTransactions.length > 0) {
            draft.attachedBankTransactions = [...context.bankTransactions];
            const sumWithdrawals = context.bankTransactions.reduce((acc: number, t: AttachedBankTransaction) => {
                const amt = Number(t.transaction.amount || 0);
                return acc + (amt < 0 ? -amt : amt);
            }, 0);
            this.amountInclVatCents = sumWithdrawals;
            this.amountExclVatCents = sumWithdrawals;
            this.paymentMethod = 'bank';
            this.selectedBankAccountId = context.bankTransactions[0].accountId;

            if (!draft.description && context.bankTransactions[0].transaction.text) {
                draft.description = context.bankTransactions[0].transaction.text;
            }
            const dateId = context.bankTransactions[0].transaction.dateId || context.bankTransactions[0].transaction.valueDateId;
            if (dateId) {
                draft.date = dateStringFromDateNumber(dateId);
            }
        }

        if (context.attachedFiles && context.attachedFiles.length > 0) {
            draft.attachedUnassignedFiles = [...context.attachedFiles];
            if (!draft.description && context.attachedFiles[0].name) {
                const nameWithoutExt = context.attachedFiles[0].name.replace(/\.[^/.]+$/, "");
                draft.description = nameWithoutExt;
            }
        }

        if (context.pendingFiles && context.pendingFiles.length > 0) {
            draft.pendingFiles = [...context.pendingFiles];
        }

        if (context.initialDate) {
            draft.date = context.initialDate;
        }
        if (context.initialDescription) {
            draft.description = context.initialDescription;
        }
        if (context.initialGrossAmount !== undefined) {
            this.amountInclVatCents = context.initialGrossAmount;
            this.amountExclVatCents = context.initialGrossAmount;
        }

        this.syncDraftMutations();
    }

    public setDraft(draft: TransactionDraft): void {
        this.draft = draft;
    }

    async mount(
        container: HTMLElement,
        draft: TransactionDraft,
        onDraftChange: () => void
    ): Promise<void> {
        this.container = container;
        this.draft = draft;
        this.onDraftChange = onDraftChange;

        await this.loadData();
        this.render();
        this.bindEvents();
        this.syncDraftMutations();
        this.updateDraftSummary();
    }

    unmount(): void {
        if (this.expenseCombobox) {
            this.expenseCombobox.destroy();
            this.expenseCombobox = null;
        }
        if (this.customPaymentCombobox) {
            this.customPaymentCombobox.destroy();
            this.customPaymentCombobox = null;
        }
        if (this.container) {
            this.container.innerHTML = '';
        }
        this.container = null;
        this.draft = null;
        this.onDraftChange = null;
    }

    reset(): void {
        this.sellerOrigin = 'se';
        this.euType = 'services';
        this.outsideEuType = 'services';
        this.amountInclVatCents = 0;
        this.amountExclVatCents = 0;
        this.vatRate = 25;
        this.customVatAmountCents = 0;
        this.expenseAccountNumber = ACCOUNT_DEFAULT_SE_EXPENSE;
        this.paymentMethod = 'bank';
        this.customPaymentAccountNumber = null;
        this.selectedBankAccountId = null;

        if (this.draft) {
            this.draft.reset();
            this.syncDraftMutations();
        }
        if (this.container && this.draft) {
            this.render();
            this.bindEvents();
            this.updateDraftSummary();
        }
    }

    validate(): ValidationResult {
        if (!this.draft) {
            return { valid: false, error: I18n.t('ERROR_INVALID_TRANSACTION') };
        }

        if (!this.draft.date) {
            return { valid: false, error: I18n.t('ERROR_DATE_REQUIRED') };
        }

        const dateId = this.draft.getDateId();
        if (dateId <= 0) {
            return { valid: false, error: I18n.t('ERROR_INVALID_DATE') };
        }

        if (this.lockedUntilDateId > 0 && dateId <= this.lockedUntilDateId) {
            return { valid: false, error: I18n.t('ERROR_DATE_LOCKED') };
        }

        if (this.grossAmountCents <= 0) {
            return { valid: false, error: I18n.t('ERROR_INVALID_AMOUNT') };
        }

        if (!this.expenseAccountNumber) {
            return { valid: false, error: I18n.t('ERROR_SELECT_EXPENSE_ACCOUNT') };
        }

        const paymentAccount = this.getPaymentAccountNumber();
        if (!paymentAccount) {
            return { valid: false, error: I18n.t('ERROR_SELECT_PAYMENT_ACCOUNT') };
        }

        if (!this.draft.isBalanced) {
            return { valid: false, error: I18n.t('ERROR_NOT_BALANCED') };
        }

        return { valid: true };
    }

    private async loadData(): Promise<void> {
        try {
            const [accountsList, settings, bankAccounts] = await Promise.all([
                this.accountingManager.getChartOfAccounts(),
                this.accountingManager.getSettings(),
                this.accountingManager.companyManager.getBankingManager().getAccounts()
            ]);

            this.lockedUntilDateId = settings?.lockedUntilDateId || 0;
            this.bankAccounts = bankAccounts || [];

            // Active accounts in GL
            const activeRawAccounts = (accountsList || []).filter(a => !a.disabled);
            this.accounts = activeRawAccounts.map(a => ({
                number: a.number || 0,
                name: a.name || '',
                description: a.description || undefined
            }));

            // Check company type (Incorporated vs Private)
            const companyDetails = this.accountingManager.companyManager.getCompanyDetails?.();
            this.isCompanyIncorporated = companyDetails?.companyType === companies.CompanyProtoRow.CompanyType.COMPANY_TYPE_INCORPORATED;

            // Filter active owner expense accounts (2010-2019 for private/partnerships, 2890-2899 for AB/corporations)
            const ownerExpenseRaw = activeRawAccounts.filter(a => {
                const num = a.number || 0;
                return (num >= 2010 && num <= 2019) || (num >= 2890 && num <= 2899);
            });

            this.activePrivateExpenseAccounts = ownerExpenseRaw.map(a => ({
                number: a.number || 0,
                name: a.name || '',
                description: a.description || undefined
            }));

            // Sort: if incorporated, prioritize 289x; if private, prioritize 201x
            this.activePrivateExpenseAccounts.sort((a, b) => {
                const aIs289 = a.number >= 2890 && a.number <= 2899;
                const bIs289 = b.number >= 2890 && b.number <= 2899;
                if (this.isCompanyIncorporated) {
                    if (aIs289 && !bIs289) return -1;
                    if (!aIs289 && bIs289) return 1;
                } else {
                    if (!aIs289 && bIs289) return -1;
                    if (aIs289 && !bIs289) return 1;
                }
                return a.number - b.number;
            });

            // Set default selected private account if not set
            if (!this.selectedPrivateAccountNumber) {
                if (this.activePrivateExpenseAccounts.length > 0) {
                    this.selectedPrivateAccountNumber = this.activePrivateExpenseAccounts[0].number;
                } else {
                    this.selectedPrivateAccountNumber = this.isCompanyIncorporated
                        ? ACCOUNT_PRIVATE_EXPENSE_CORPORATION
                        : ACCOUNT_PRIVATE_EXPENSE_SOLE_PROPRIETOR;
                }
            }

            if (this.bankAccounts.length > 0 && this.selectedBankAccountId === null) {
                this.selectedBankAccountId = this.bankAccounts[0].accountId || null;
            }
        } catch (e) {
            console.error("Failed to load accounts for PurchaseWorkflow:", e);
        }
    }

    private getPaymentAccountNumber(): number | null {
        if (this.hasAttachedBankTransactions()) {
            const bankTx = this.draft!.attachedBankTransactions[0];
            const bankAcc = this.bankAccounts.find(a => a.accountId === bankTx.accountId);
            return bankAcc?.accountingAccountNumber || ACCOUNT_BANK_DEFAULT;
        }

        switch (this.paymentMethod) {
            case 'bank': {
                if (this.selectedBankAccountId) {
                    const bankAcc = this.bankAccounts.find(a => a.accountId === this.selectedBankAccountId);
                    if (bankAcc?.accountingAccountNumber) return bankAcc.accountingAccountNumber;
                }
                return ACCOUNT_BANK_DEFAULT;
            }
            case 'private':
                return this.selectedPrivateAccountNumber || (this.isCompanyIncorporated ? ACCOUNT_PRIVATE_EXPENSE_CORPORATION : ACCOUNT_PRIVATE_EXPENSE_SOLE_PROPRIETOR);
            case 'cash':
                return ACCOUNT_CASH;
            case 'supplier_invoice':
                return ACCOUNT_SUPPLIER_INVOICE;
            case 'other':
                return this.customPaymentAccountNumber;
            default:
                return ACCOUNT_BANK_DEFAULT;
        }
    }

    private hasAttachedBankTransactions(): boolean {
        return !!(this.draft && this.draft.attachedBankTransactions && this.draft.attachedBankTransactions.length > 0);
    }

    public calculateVatAndNet(): { vatCents: number; netCents: number; calculatedReverseVatCents: number } {
        const gross = this.grossAmountCents;
        if (gross <= 0) {
            return { vatCents: 0, netCents: 0, calculatedReverseVatCents: 0 };
        }

        if (this.sellerOrigin === 'se') {
            if (this.vatRate === -1) {
                const vat = Math.min(this.customVatAmountCents, gross);
                return { vatCents: vat, netCents: gross - vat, calculatedReverseVatCents: 0 };
            } else if (this.vatRate > 0) {
                const rateFraction = this.vatRate / 100;
                // VAT = Gross * (Rate / (1 + Rate))
                const vat = Math.round(gross * (rateFraction / (1 + rateFraction)));
                return { vatCents: vat, netCents: gross - vat, calculatedReverseVatCents: 0 };
            } else {
                return { vatCents: 0, netCents: gross, calculatedReverseVatCents: 0 };
            }
        } else if (this.sellerOrigin === 'eu') {
            if (this.euType === 'foreign_vat') {
                return { vatCents: 0, netCents: gross, calculatedReverseVatCents: 0 };
            } else {
                // Reverse charge 25% on gross amount
                const revVat = Math.round(gross * 0.25);
                return { vatCents: 0, netCents: gross, calculatedReverseVatCents: revVat };
            }
        } else {
            // outside_eu
            if (this.outsideEuType === 'services') {
                const revVat = Math.round(gross * 0.25);
                return { vatCents: 0, netCents: gross, calculatedReverseVatCents: revVat };
            } else {
                return { vatCents: 0, netCents: gross, calculatedReverseVatCents: 0 };
            }
        }
    }

    public syncDraftMutations(): void {
        if (!this.draft) return;

        const mutations: AccountMutation[] = [];
        const { vatCents, netCents, calculatedReverseVatCents } = this.calculateVatAndNet();
        const paymentAcc = this.getPaymentAccountNumber();
        const gross = this.grossAmountCents;

        if (this.sellerOrigin === 'se') {
            // Debit: Expense
            if (this.expenseAccountNumber && netCents > 0) {
                mutations.push({
                    id: crypto.randomUUID(),
                    accountNumber: this.expenseAccountNumber,
                    debit: netCents,
                    credit: 0
                });
            }
            // Debit: Input VAT (2640)
            if (vatCents > 0) {
                mutations.push({
                    id: crypto.randomUUID(),
                    accountNumber: ACCOUNT_INGAENDE_MOMS,
                    debit: vatCents,
                    credit: 0
                });
            }
            // Credit: Payment
            if (paymentAcc && gross > 0) {
                mutations.push({
                    id: crypto.randomUUID(),
                    accountNumber: paymentAcc,
                    debit: 0,
                    credit: gross
                });
            }
        } else if (this.sellerOrigin === 'eu') {
            // Debit: Expense
            if (this.expenseAccountNumber && gross > 0) {
                mutations.push({
                    id: crypto.randomUUID(),
                    accountNumber: this.expenseAccountNumber,
                    debit: gross,
                    credit: 0
                });
            }
            if (this.euType !== 'foreign_vat' && calculatedReverseVatCents > 0) {
                // Swedish VAT declaration base account: 4515 for goods (Ruta 20), 4535 for services (Ruta 21)
                const baseAccount = this.euType === 'goods' ? ACCOUNT_EU_GOODS_BASE : ACCOUNT_EU_SERVICES_BASE;
                if (this.expenseAccountNumber !== baseAccount && gross > 0) {
                    mutations.push({
                        id: crypto.randomUUID(),
                        accountNumber: baseAccount,
                        debit: gross,
                        credit: 0
                    });
                    mutations.push({
                        id: crypto.randomUUID(),
                        accountNumber: ACCOUNT_REVERSE_VAT_ADJUSTMENT,
                        debit: 0,
                        credit: gross
                    });
                }
                // Debit: Calculated Input VAT (2645 - Ruta 48)
                mutations.push({
                    id: crypto.randomUUID(),
                    accountNumber: ACCOUNT_INGAENDE_MOMS_UTLAND,
                    debit: calculatedReverseVatCents,
                    credit: 0
                });
                // Credit: Calculated Output VAT (2614 - Ruta 30)
                const outputVatAcc = this.euType === 'goods' ? ACCOUNT_UTGAENDE_MOMS_EU_VARA : ACCOUNT_UTGAENDE_MOMS_EU_TJENST;
                mutations.push({
                    id: crypto.randomUUID(),
                    accountNumber: outputVatAcc,
                    debit: 0,
                    credit: calculatedReverseVatCents
                });
            }
            // Credit: Payment
            if (paymentAcc && gross > 0) {
                mutations.push({
                    id: crypto.randomUUID(),
                    accountNumber: paymentAcc,
                    debit: 0,
                    credit: gross
                });
            }
        } else {
            // outside_eu
            if (this.expenseAccountNumber && gross > 0) {
                mutations.push({
                    id: crypto.randomUUID(),
                    accountNumber: this.expenseAccountNumber,
                    debit: gross,
                    credit: 0
                });
            }
            if (this.outsideEuType === 'services' && calculatedReverseVatCents > 0) {
                // Swedish VAT declaration base account: 4545 for outside EU services (Ruta 22)
                if (this.expenseAccountNumber !== ACCOUNT_OUTSIDE_EU_SERVICES_BASE && gross > 0) {
                    mutations.push({
                        id: crypto.randomUUID(),
                        accountNumber: ACCOUNT_OUTSIDE_EU_SERVICES_BASE,
                        debit: gross,
                        credit: 0
                    });
                    mutations.push({
                        id: crypto.randomUUID(),
                        accountNumber: ACCOUNT_REVERSE_VAT_ADJUSTMENT,
                        debit: 0,
                        credit: gross
                    });
                }
                // Debit: Calculated Input VAT (2645 - Ruta 48)
                mutations.push({
                    id: crypto.randomUUID(),
                    accountNumber: ACCOUNT_INGAENDE_MOMS_UTLAND,
                    debit: calculatedReverseVatCents,
                    credit: 0
                });
                // Credit: Calculated Output VAT (2624 - Ruta 30)
                mutations.push({
                    id: crypto.randomUUID(),
                    accountNumber: ACCOUNT_UTGAENDE_MOMS_UTANFOR_EU_TJENST,
                    debit: 0,
                    credit: calculatedReverseVatCents
                });
            }
            // Credit: Payment
            if (paymentAcc && gross > 0) {
                mutations.push({
                    id: crypto.randomUUID(),
                    accountNumber: paymentAcc,
                    debit: 0,
                    credit: gross
                });
            }
        }

        // Ensure minimum 2 items
        while (mutations.length < 2) {
            mutations.push({
                id: crypto.randomUUID(),
                accountNumber: null,
                debit: 0,
                credit: 0
            });
        }

        this.draft.mutations = mutations;
        if (this.onDraftChange) {
            this.onDraftChange();
        }
    }

    private isReadOnly(): boolean {
        return isReadOnlyMode(this.accountingManager.companyManager?.getCompanyId?.() ?? undefined);
    }

    private render(): void {
        if (!this.container || !this.draft) return;

        const isBankCoupled = this.hasAttachedBankTransactions();
        const isVatIncl = this.isVatInclusiveMode();
        const inclVatKr = this.amountInclVatCents > 0 ? (this.amountInclVatCents / 100).toFixed(2).replace('.', ',') : '';
        const exclVatKr = this.amountExclVatCents > 0 ? (this.amountExclVatCents / 100).toFixed(2).replace('.', ',') : '';
        const customVatKr = this.customVatAmountCents > 0 ? (this.customVatAmountCents / 100).toFixed(2).replace('.', ',') : '';
        const isBankMethod = this.paymentMethod === 'bank';

        this.container.innerHTML = `
            <div class="purchase-workflow-card transaction-workflow-form">
                <!-- Section 1: General Info -->
                <div class="workflow-section">
                    <div class="transaction-meta-grid">
                        <div class="form-group flex-1">
                            <label class="form-label" for="pw-date-input" data-i18n="TRANSACTION_DATE">${I18n.t('TRANSACTION_DATE')}</label>
                            <input type="date" id="pw-date-input" class="form-input" value="${this.draft.date || ''}" data-write-action />
                        </div>
                        <div class="form-group flex-2">
                            <label class="form-label" for="pw-supplier-input" data-i18n="SUPPLIER_OR_DESC">${I18n.t('SUPPLIER_OR_DESC')}</label>
                            <input type="text" id="pw-supplier-input" class="form-input"
                                   placeholder="${I18n.t('SUPPLIER_PLACEHOLDER')}"
                                   value="${this.draft.description || ''}" data-write-action />
                        </div>
                    </div>
                </div>

                <!-- Section 2: Seller Origin -->
                <div class="workflow-section">
                    <label class="form-label" data-i18n="SELLER_ORIGIN">${I18n.t('SELLER_ORIGIN')}</label>
                    <div class="seller-origin-pills">
                        <button type="button" class="origin-pill-btn ${this.sellerOrigin === 'se' ? 'active' : ''}" data-origin="se" data-write-action>
                            🇸🇪 ${I18n.t('SELLER_SWEDEN')}
                        </button>
                        <button type="button" class="origin-pill-btn ${this.sellerOrigin === 'eu' ? 'active' : ''}" data-origin="eu" data-write-action>
                            🇪🇺 ${I18n.t('SELLER_EU')}
                        </button>
                        <button type="button" class="origin-pill-btn ${this.sellerOrigin === 'outside_eu' ? 'active' : ''}" data-origin="outside_eu" data-write-action>
                            🌍 ${I18n.t('SELLER_OUTSIDE_EU')}
                        </button>
                    </div>

                    <!-- EU Subtype Options -->
                    <div id="pw-eu-options" class="origin-subtype-box ${this.sellerOrigin === 'eu' ? '' : 'hidden'}">
                        <div class="radio-options-row">
                            <label class="radio-label">
                                <input type="radio" name="pw-eu-type" value="services" ${this.euType === 'services' ? 'checked' : ''} data-write-action>
                                <span>${I18n.t('PURCHASE_TYPE_SERVICES_REVERSE_CHARGE')}</span>
                            </label>
                            <label class="radio-label">
                                <input type="radio" name="pw-eu-type" value="goods" ${this.euType === 'goods' ? 'checked' : ''} data-write-action>
                                <span>${I18n.t('PURCHASE_TYPE_GOODS_REVERSE_CHARGE')}</span>
                            </label>
                            <label class="radio-label">
                                <input type="radio" name="pw-eu-type" value="foreign_vat" ${this.euType === 'foreign_vat' ? 'checked' : ''} data-write-action>
                                <span>${I18n.t('PURCHASE_TYPE_FOREIGN_VAT')}</span>
                            </label>
                        </div>
                    </div>

                    <!-- Outside EU Subtype Options -->
                    <div id="pw-outside-eu-options" class="origin-subtype-box ${this.sellerOrigin === 'outside_eu' ? '' : 'hidden'}">
                        <div class="radio-options-row">
                            <label class="radio-label">
                                <input type="radio" name="pw-outside-eu-type" value="services" ${this.outsideEuType === 'services' ? 'checked' : ''} data-write-action>
                                <span>${I18n.t('PURCHASE_TYPE_SERVICES_OUTSIDE_EU')}</span>
                            </label>
                            <label class="radio-label">
                                <input type="radio" name="pw-outside-eu-type" value="goods" ${this.outsideEuType === 'goods' ? 'checked' : ''} data-write-action>
                                <span>${I18n.t('PURCHASE_TYPE_GOODS_IMPORT')}</span>
                            </label>
                        </div>
                    </div>
                </div>

                <!-- Section 3: Amount, VAT & Expense Account -->
                <div class="workflow-section">
                    <div class="form-grid-3">
                        <!-- VAT-inclusive amount field (Sweden / EU foreign VAT) -->
                        <div class="form-group ${isVatIncl ? '' : 'hidden'}" id="pw-amount-incl-vat-group">
                            <label class="form-label" for="pw-amount-incl-vat" data-i18n="TOTAL_AMOUNT_GROSS">${I18n.t('TOTAL_AMOUNT_GROSS')}</label>
                            <div class="input-unit-wrapper">
                                <input type="text" id="pw-amount-incl-vat" class="form-input text-right"
                                       placeholder="0,00"
                                       value="${inclVatKr}"
                                       ${isBankCoupled ? 'readonly' : ''} data-write-action />
                                <span class="input-unit">kr</span>
                            </div>
                            ${isBankCoupled ? `<small class="text-muted text-xs">${I18n.t('COUPLED_BANK_TRANSACTION_LOCKED_DESC')}</small>` : ''}
                        </div>

                        <!-- VAT-exclusive amount field (EU reverse charge / Outside EU) -->
                        <div class="form-group ${!isVatIncl ? '' : 'hidden'}" id="pw-amount-excl-vat-group">
                            <label class="form-label" for="pw-amount-excl-vat" data-i18n="TOTAL_AMOUNT_EXCL_VAT">${I18n.t('TOTAL_AMOUNT_EXCL_VAT')}</label>
                            <div class="input-unit-wrapper">
                                <input type="text" id="pw-amount-excl-vat" class="form-input text-right"
                                       placeholder="0,00"
                                       value="${exclVatKr}"
                                       ${isBankCoupled ? 'readonly' : ''} data-write-action />
                                <span class="input-unit">kr</span>
                            </div>
                            ${isBankCoupled ? `<small class="text-muted text-xs">${I18n.t('COUPLED_BANK_TRANSACTION_LOCKED_DESC')}</small>` : ''}
                        </div>

                        <div class="form-group ${this.sellerOrigin === 'se' ? '' : 'hidden'}" id="pw-vat-group">
                            <label class="form-label" data-i18n="VAT_RATE">${I18n.t('VAT_RATE')}</label>
                            <div class="vat-pills-row" id="pw-vat-pills">
                                <button type="button" class="vat-pill-btn ${this.vatRate === 25 ? 'active' : ''}" data-rate="25" data-write-action>${I18n.t('VAT_25')}</button>
                                <button type="button" class="vat-pill-btn ${this.vatRate === 12 ? 'active' : ''}" data-rate="12" data-write-action>${I18n.t('VAT_12')}</button>
                                <button type="button" class="vat-pill-btn ${this.vatRate === 6 ? 'active' : ''}" data-rate="6" data-write-action>${I18n.t('VAT_6')}</button>
                                <button type="button" class="vat-pill-btn ${this.vatRate === 0 ? 'active' : ''}" data-rate="0" data-write-action>${I18n.t('VAT_0')}</button>
                                <button type="button" class="vat-pill-btn ${this.vatRate === -1 ? 'active' : ''}" data-rate="-1" data-write-action>${I18n.t('VAT_CUSTOM')}</button>
                            </div>
                            <div id="pw-custom-vat-container" class="mt-2 ${this.vatRate === -1 && this.sellerOrigin === 'se' ? '' : 'hidden'}">
                                <div class="input-unit-wrapper">
                                    <input type="text" id="pw-custom-vat" class="form-input text-right"
                                           placeholder="0,00"
                                           value="${customVatKr}" data-write-action />
                                    <span class="input-unit">kr moms</span>
                                </div>
                            </div>
                        </div>

                        <div class="form-group">
                            <label class="form-label" data-i18n="EXPENSE_ACCOUNT">${I18n.t('EXPENSE_ACCOUNT')}</label>
                            <div id="pw-expense-combobox-container"></div>
                        </div>
                    </div>
                </div>

                <!-- Section 4: Payment Method -->
                <div class="workflow-section">
                    <label class="form-label" data-i18n="PAYMENT_METHOD">${I18n.t('PAYMENT_METHOD')}</label>
                    ${isBankCoupled ? `
                        <div class="bank-coupled-info-box">
                            <span class="badge-icon">🏦</span>
                            <div>
                                <strong>${I18n.t('PAYMENT_METHOD_BANK')}</strong>
                                <p class="text-xs text-muted">${I18n.t('COUPLED_BANK_TRANSACTION_LOCKED_DESC')}</p>
                            </div>
                        </div>
                    ` : `
                        <div class="payment-methods-grid">
                            <label class="payment-method-card ${this.paymentMethod === 'bank' ? 'active' : ''}">
                                <input type="radio" name="pw-payment-method" value="bank" ${this.paymentMethod === 'bank' ? 'checked' : ''} data-write-action>
                                <div class="pm-icon">🏦</div>
                                <div class="pm-text">
                                    <div class="pm-title">${I18n.t('PAYMENT_METHOD_BANK')}</div>
                                    ${this.bankAccounts.length > 1 ? `
                                        <select id="pw-bank-account-select" class="form-select form-select-xs mt-1" data-write-action>
                                            ${this.bankAccounts.map(b => `<option value="${b.accountId}" ${b.accountId === this.selectedBankAccountId ? 'selected' : ''}>${b.bankName ? b.bankName + ' ' : ''}${b.accountName || ''} (${b.accountingAccountNumber || 1930})</option>`).join('')}
                                        </select>
                                    ` : `
                                        <div class="pm-sub">${this.getBankAccountLabel()}</div>
                                    `}
                                </div>
                            </label>

                            <label class="payment-method-card ${this.paymentMethod === 'private' ? 'active' : ''}">
                                <input type="radio" name="pw-payment-method" value="private" ${this.paymentMethod === 'private' ? 'checked' : ''} data-write-action>
                                <div class="pm-icon">💳</div>
                                <div class="pm-text">
                                    <div class="pm-title">${I18n.t('PAYMENT_METHOD_PRIVATE_EXPENSE')}</div>
                                    ${this.activePrivateExpenseAccounts.length > 1 ? `
                                        <select id="pw-private-account-select" class="form-select form-select-xs mt-1" data-write-action>
                                            ${this.activePrivateExpenseAccounts.map(a => `<option value="${a.number}" ${a.number === this.selectedPrivateAccountNumber ? 'selected' : ''}>${a.number} - ${a.name}</option>`).join('')}
                                        </select>
                                    ` : `
                                        <div class="pm-sub">${this.getPrivateAccountLabel()}</div>
                                    `}
                                </div>
                            </label>

                            <label class="payment-method-card ${this.paymentMethod === 'cash' ? 'active' : ''}">
                                <input type="radio" name="pw-payment-method" value="cash" ${this.paymentMethod === 'cash' ? 'checked' : ''} data-write-action>
                                <div class="pm-icon">💵</div>
                                <div class="pm-text">
                                    <div class="pm-title">${I18n.t('PAYMENT_METHOD_CASH')}</div>
                                    <div class="pm-sub">Konto ${ACCOUNT_CASH}</div>
                                </div>
                            </label>

                            <label class="payment-method-card ${this.paymentMethod === 'supplier_invoice' ? 'active' : ''}">
                                <input type="radio" name="pw-payment-method" value="supplier_invoice" ${this.paymentMethod === 'supplier_invoice' ? 'checked' : ''} data-write-action>
                                <div class="pm-icon">📄</div>
                                <div class="pm-text">
                                    <div class="pm-title">${I18n.t('PAYMENT_METHOD_SUPPLIER_INVOICE')}</div>
                                    <div class="pm-sub">Konto ${ACCOUNT_SUPPLIER_INVOICE}</div>
                                </div>
                            </label>

                            <label class="payment-method-card ${this.paymentMethod === 'other' ? 'active' : ''}">
                                <input type="radio" name="pw-payment-method" value="other" ${this.paymentMethod === 'other' ? 'checked' : ''} data-write-action>
                                <div class="pm-icon">⚙️</div>
                                <div class="pm-text">
                                    <div class="pm-title">${I18n.t('PAYMENT_METHOD_OTHER')}</div>
                                    <div class="pm-sub">${this.customPaymentAccountNumber || I18n.t('SELECT_ACCOUNT')}</div>
                                </div>
                            </label>
                        </div>

                        <div id="pw-custom-payment-container" class="mt-2 ${this.paymentMethod === 'other' ? '' : 'hidden'}">
                            <label class="form-label">${I18n.t('SELECT_ACCOUNT')}</label>
                            <div id="pw-custom-payment-combobox"></div>
                        </div>
                    `}
                </div>

                <!-- Section 5: Attachments & Bank Transactions -->
                <div class="workflow-section">
                    <div class="workflow-dual-cards ${isBankMethod ? '' : 'single-col'}">
                        <!-- Documents card -->
                        <div class="workflow-card-col">
                            <div class="flex-between mb-2">
                                <h4 class="m-0">${I18n.t('DOCUMENTS')}</h4>
                                <button type="button" id="pw-attach-unassigned-btn" class="btn btn-secondary btn-sm" data-write-action>
                                    <span>📥</span> ${I18n.t('INBOX')}
                                </button>
                            </div>
                            <div id="pw-attachments-gallery" class="workflow-attachments-gallery"></div>
                            <div id="pw-upload-dropzone" class="workflow-mini-dropzone mt-2" data-write-action>
                                <span>📎</span> ${I18n.t('DROP_FILES_HERE')}
                                <input type="file" id="pw-file-input" class="hidden" multiple accept="image/*,application/pdf" data-write-action />
                            </div>
                        </div>

                        <!-- Bank links card (Active only when bank account is selected) -->
                        ${isBankMethod ? `
                            <div class="workflow-card-col" id="pw-bank-tx-col">
                                <div class="flex-between mb-2">
                                    <h4 class="m-0">${I18n.t('BANK_ACCOUNTS')}</h4>
                                    <button type="button" id="pw-link-bank-tx-btn" class="btn btn-secondary btn-sm" data-write-action>
                                        <span>🔗</span> ${I18n.t('AUDIT_ACTION_BANK_RECONCILE')}
                                    </button>
                                </div>
                                <div id="pw-bank-tx-gallery" class="workflow-bank-gallery"></div>
                            </div>
                        ` : ''}
                    </div>
                </div>

                <!-- Section 6: Live Draft Review -->
                <div class="workflow-section draft-review-section">
                    <h3 class="draft-review-title">
                        <span>📝</span> ${I18n.t('TRANSACTION_DRAFT_PREVIEW')}
                    </h3>
                    <div id="pw-draft-summary" class="draft-summary-container"></div>
                </div>
            </div>
        `;

        this.attachmentsGalleryEl = this.container.querySelector('#pw-attachments-gallery');
        this.bankTxGalleryEl = this.container.querySelector('#pw-bank-tx-gallery');
        this.draftSummaryEl = this.container.querySelector('#pw-draft-summary');

        this.mountComboboxes();
        this.renderAttachments();
        if (isBankMethod) {
            this.renderBankTransactions();
        }
        applyReadOnlyControlState(this.container, this.isReadOnly());
    }

    private getBankAccountLabel(): string {
        if (this.selectedBankAccountId) {
            const acc = this.bankAccounts.find(a => a.accountId === this.selectedBankAccountId);
            if (acc) return `${acc.bankName ? acc.bankName + ' ' : ''}${acc.accountName || ''} (${acc.accountingAccountNumber || ACCOUNT_BANK_DEFAULT})`;
        }
        return `Konto ${ACCOUNT_BANK_DEFAULT}`;
    }

    private getPrivateAccountLabel(): string {
        if (this.selectedPrivateAccountNumber) {
            const acc = this.accounts.find(a => a.number === this.selectedPrivateAccountNumber);
            if (acc) return `${acc.number} - ${acc.name}`;
            return `Konto ${this.selectedPrivateAccountNumber}`;
        }
        const defaultAcc = this.isCompanyIncorporated ? ACCOUNT_PRIVATE_EXPENSE_CORPORATION : ACCOUNT_PRIVATE_EXPENSE_SOLE_PROPRIETOR;
        const acc = this.accounts.find(a => a.number === defaultAcc);
        if (acc) return `${acc.number} - ${acc.name}`;
        return `Konto ${defaultAcc}`;
    }

    private mountComboboxes(): void {
        const expenseContainer = this.container?.querySelector('#pw-expense-combobox-container') as HTMLElement | null;
        if (expenseContainer) {
            this.expenseCombobox = new AccountCombobox(
                expenseContainer,
                this.accounts,
                this.expenseAccountNumber,
                (accNum) => {
                    this.expenseAccountNumber = accNum;
                    this.syncDraftMutations();
                    this.updateDraftSummary();
                }
            );
        }

        const customPaymentContainer = this.container?.querySelector('#pw-custom-payment-combobox') as HTMLElement | null;
        if (customPaymentContainer) {
            this.customPaymentCombobox = new AccountCombobox(
                customPaymentContainer,
                this.accounts,
                this.customPaymentAccountNumber,
                (accNum) => {
                    this.customPaymentAccountNumber = accNum;
                    this.syncDraftMutations();
                    this.updateDraftSummary();
                }
            );
        }
    }

    private bindEvents(): void {
        if (!this.container || !this.draft) return;

        this.dateInput = this.container.querySelector('#pw-date-input');
        this.supplierInput = this.container.querySelector('#pw-supplier-input');
        this.amountInclVatInput = this.container.querySelector('#pw-amount-incl-vat');
        this.amountExclVatInput = this.container.querySelector('#pw-amount-excl-vat');
        this.grossAmountInput = this.isVatInclusiveMode() ? this.amountInclVatInput : this.amountExclVatInput;
        this.customVatInput = this.container.querySelector('#pw-custom-vat');
        this.attachmentsGalleryEl = this.container.querySelector('#pw-attachments-gallery');
        this.bankTxGalleryEl = this.container.querySelector('#pw-bank-tx-gallery');
        this.draftSummaryEl = this.container.querySelector('#pw-draft-summary');

        if (this.dateInput) {
            this.dateInput.addEventListener('change', () => {
                this.draft!.date = this.dateInput?.value || '';
                this.syncDraftMutations();
                this.updateDraftSummary();
            });
        }

        if (this.supplierInput) {
            this.supplierInput.addEventListener('input', () => {
                this.draft!.description = this.supplierInput?.value || '';
                this.syncDraftMutations();
                this.updateDraftSummary();
            });
        }

        if (this.amountInclVatInput) {
            this.amountInclVatInput.addEventListener('input', () => {
                const valStr = this.amountInclVatInput?.value.replace(',', '.') || '0';
                const parsed = parseFloat(valStr);
                this.amountInclVatCents = isNaN(parsed) ? 0 : Math.round(parsed * 100);
                this.syncDraftMutations();
                this.updateDraftSummary();
            });
        }

        if (this.amountExclVatInput) {
            this.amountExclVatInput.addEventListener('input', () => {
                const valStr = this.amountExclVatInput?.value.replace(',', '.') || '0';
                const parsed = parseFloat(valStr);
                this.amountExclVatCents = isNaN(parsed) ? 0 : Math.round(parsed * 100);
                this.syncDraftMutations();
                this.updateDraftSummary();
            });
        }

        if (this.customVatInput) {
            this.customVatInput.addEventListener('input', () => {
                const valStr = this.customVatInput?.value.replace(',', '.') || '0';
                const parsed = parseFloat(valStr);
                this.customVatAmountCents = isNaN(parsed) ? 0 : Math.round(parsed * 100);
                this.syncDraftMutations();
                this.updateDraftSummary();
            });
        }

        // Seller Origin buttons
        const originBtns = this.container.querySelectorAll('.origin-pill-btn');
        originBtns.forEach(btn => {
            btn.addEventListener(HTTP_EVENT_CLICK, (e) => {
                const target = e.currentTarget as HTMLElement;
                const origin = target.getAttribute('data-origin') as SellerOrigin;
                if (origin && origin !== this.sellerOrigin) {
                    this.sellerOrigin = origin;
                    this.updateSellerOriginDefaults();
                    this.render();
                    this.bindEvents();
                    this.syncDraftMutations();
                    this.updateDraftSummary();
                }
            });
        });

        // EU radio options
        const euRadios = this.container.querySelectorAll('input[name="pw-eu-type"]');
        euRadios.forEach(radio => {
            radio.addEventListener('change', (e) => {
                const target = e.target as HTMLInputElement;
                this.euType = target.value as EuPurchaseType;
                this.updateAmountFieldsVisibility();
                this.syncDraftMutations();
                this.updateDraftSummary();
            });
        });

        // Outside EU radio options
        const outsideEuRadios = this.container.querySelectorAll('input[name="pw-outside-eu-type"]');
        outsideEuRadios.forEach(radio => {
            radio.addEventListener('change', (e) => {
                const target = e.target as HTMLInputElement;
                this.outsideEuType = target.value as OutsideEuPurchaseType;
                this.updateAmountFieldsVisibility();
                this.syncDraftMutations();
                this.updateDraftSummary();
            });
        });

        // VAT rate buttons
        const vatBtns = this.container.querySelectorAll('.vat-pill-btn');
        vatBtns.forEach(btn => {
            btn.addEventListener(HTTP_EVENT_CLICK, (e) => {
                const target = e.currentTarget as HTMLElement;
                const rate = parseInt(target.getAttribute('data-rate') || '25', 10);
                this.vatRate = rate;

                vatBtns.forEach(b => b.classList.toggle('active', b === target));
                const customVatContainer = this.container?.querySelector('#pw-custom-vat-container');
                if (customVatContainer) {
                    customVatContainer.classList.toggle('hidden', rate !== -1);
                }

                this.syncDraftMutations();
                this.updateDraftSummary();
            });
        });

        // Payment method radios
        const pmRadios = this.container.querySelectorAll('input[name="pw-payment-method"]');
        pmRadios.forEach(radio => {
            radio.addEventListener('change', (e) => {
                const target = e.target as HTMLInputElement;
                this.paymentMethod = target.value as PaymentMethodType;

                this.render();
                this.bindEvents();
                this.syncDraftMutations();
                this.updateDraftSummary();
            });
        });

        // Bank account select
        const bankSelect = this.container.querySelector('#pw-bank-account-select') as HTMLSelectElement | null;
        if (bankSelect) {
            bankSelect.addEventListener(HTTP_EVENT_CLICK, (e) => e.stopPropagation());
            bankSelect.addEventListener('change', (e) => {
                e.stopPropagation();
                this.selectedBankAccountId = parseInt(bankSelect.value, 10);
                this.paymentMethod = 'bank';
                this.syncDraftMutations();
                this.updateDraftSummary();
            });
        }

        // Private expense account select
        const privateSelect = this.container.querySelector('#pw-private-account-select') as HTMLSelectElement | null;
        if (privateSelect) {
            privateSelect.addEventListener(HTTP_EVENT_CLICK, (e) => e.stopPropagation());
            privateSelect.addEventListener('change', (e) => {
                e.stopPropagation();
                this.selectedPrivateAccountNumber = parseInt(privateSelect.value, 10);
                this.paymentMethod = 'private';
                this.syncDraftMutations();
                this.updateDraftSummary();
            });
        }

        // Attachments upload and inbox buttons
        const uploadZone = this.container.querySelector('#pw-upload-dropzone') as HTMLElement | null;
        const fileInput = this.container.querySelector('#pw-file-input') as HTMLInputElement | null;
        const attachInboxBtn = this.container.querySelector('#pw-attach-unassigned-btn') as HTMLButtonElement | null;

        if (uploadZone && fileInput) {
            uploadZone.addEventListener(HTTP_EVENT_CLICK, () => {
                if (this.isReadOnly()) return;
                fileInput.click();
            });
            fileInput.addEventListener('change', () => {
                if (this.isReadOnly()) {
                    fileInput.value = '';
                    return;
                }
                if (fileInput.files && fileInput.files.length > 0) {
                    for (let i = 0; i < fileInput.files.length; i++) {
                        this.draft!.pendingFiles.push(fileInput.files[i]);
                    }
                    fileInput.value = '';
                    this.renderAttachments();
                    this.syncDraftMutations();
                }
            });

            uploadZone.addEventListener('dragover', (e) => {
                e.preventDefault();
                if (this.isReadOnly()) return;
                uploadZone.classList.add(CLASS_DRAGOVER);
            });
            uploadZone.addEventListener('dragleave', () => uploadZone.classList.remove(CLASS_DRAGOVER));
            uploadZone.addEventListener('drop', (e) => {
                e.preventDefault();
                uploadZone.classList.remove(CLASS_DRAGOVER);
                if (this.isReadOnly()) return;
                if (e.dataTransfer?.files && e.dataTransfer.files.length > 0) {
                    for (let i = 0; i < e.dataTransfer.files.length; i++) {
                        this.draft!.pendingFiles.push(e.dataTransfer.files[i]);
                    }
                    this.renderAttachments();
                    this.syncDraftMutations();
                }
            });
        }

        if (attachInboxBtn) {
            attachInboxBtn.addEventListener(HTTP_EVENT_CLICK, async () => {
                if (this.isReadOnly()) return;
                const filesManager = this.accountingManager.companyManager.getFilesManager();
                await showUnassignedFilesModal(filesManager, async (fileId: number | string) => {
                    const unassignedList = await filesManager.getUnassignedFiles();
                    const selected = unassignedList.find(f => String(f.fileId) === String(fileId));
                    if (selected && !this.draft!.attachedUnassignedFiles.some(f => String(f.fileId) === String(selected.fileId))) {
                        this.draft!.attachedUnassignedFiles.push(selected);
                        this.renderAttachments();
                        this.syncDraftMutations();
                    }
                });
            });
        }

        // Link bank transaction modal button
        const linkBankBtn = this.container.querySelector('#pw-link-bank-tx-btn') as HTMLButtonElement | null;
        if (linkBankBtn) {
            linkBankBtn.addEventListener(HTTP_EVENT_CLICK, async () => {
                if (this.isReadOnly()) return;
                const bankingMgr = this.accountingManager.companyManager.getBankingManager();
                const bankAccounts = await bankingMgr.getAccounts();
                const targets = bankAccounts.map(b => ({
                    bankAccount: b,
                    targetAmount: -this.grossAmountCents
                }));

                await showAttachBankTransactionsModal({
                    bankingManager: bankingMgr,
                    targets,
                    existingSelected: this.draft!.attachedBankTransactions,
                    onConfirm: (selectedList: AttachedBankTxItem[]) => {
                        this.draft!.attachedBankTransactions = selectedList;
                        if (selectedList.length > 0) {
                            const sumWithdrawals = selectedList.reduce((acc: number, t: AttachedBankTxItem) => {
                                const amt = Number(t.transaction.amount || 0);
                                return acc + (amt < 0 ? -amt : amt);
                            }, 0);
                            this.amountInclVatCents = sumWithdrawals;
                            this.amountExclVatCents = sumWithdrawals;
                            this.paymentMethod = 'bank';
                            this.selectedBankAccountId = selectedList[0].accountId;
                        }
                        this.render();
                        this.bindEvents();
                        this.syncDraftMutations();
                        this.updateDraftSummary();
                    }
                });
            });
        }
    }

    private updateSellerOriginDefaults(): void {
        if (!this.expenseAccountNumber) {
            this.expenseAccountNumber = ACCOUNT_DEFAULT_SE_EXPENSE;
        }

        if (this.expenseCombobox && this.expenseAccountNumber) {
            this.expenseCombobox.setValue(this.expenseAccountNumber);
        }
    }

    private updateAmountFieldsVisibility(): void {
        const isVatIncl = this.isVatInclusiveMode();
        const inclGroup = this.container?.querySelector('#pw-amount-incl-vat-group');
        const exclGroup = this.container?.querySelector('#pw-amount-excl-vat-group');
        if (inclGroup && exclGroup) {
            inclGroup.classList.toggle('hidden', !isVatIncl);
            exclGroup.classList.toggle('hidden', isVatIncl);
        }
        this.grossAmountInput = isVatIncl ? this.amountInclVatInput : this.amountExclVatInput;
    }

    private renderAttachments(): void {
        if (!this.attachmentsGalleryEl || !this.draft) return;

        const filesList = [...this.draft.attachedUnassignedFiles, ...this.draft.pendingFiles];
        if (filesList.length === 0) {
            this.attachmentsGalleryEl.innerHTML = `<span class="text-xs text-muted">Inga underlag bifogade</span>`;
            return;
        }

        this.attachmentsGalleryEl.innerHTML = filesList.map((file, idx) => {
            const isPending = file instanceof File;
            const rawName = isPending ? (file as File).name : (file as files.IFileMetadataProto).name || 'Dokument';
            const safeName = escapeHtml(rawName);
            const thumb = !isPending && (file as files.IFileMetadataProto).thumbnail
                ? thumbnailToDataUrl((file as files.IFileMetadataProto).thumbnail!)
                : '';

            return `
                <div class="workflow-attach-pill" data-idx="${idx}">
                    ${thumb ? `<img src="${thumb}" class="attach-mini-thumb" />` : `<span>📄</span>`}
                    <span class="attach-pill-name" title="${safeName}">${safeName}</span>
                    <button type="button" class="btn-remove-attach" data-idx="${idx}" data-write-action>&times;</button>
                </div>
            `;
        }).join('');

        const removeBtns = this.attachmentsGalleryEl.querySelectorAll('.btn-remove-attach');
        removeBtns.forEach(btn => {
            btn.addEventListener(HTTP_EVENT_CLICK, (e) => {
                e.stopPropagation();
                if (this.isReadOnly()) return;
                const idx = parseInt((e.currentTarget as HTMLElement).getAttribute('data-idx') || '-1', 10);
                if (idx >= 0) {
                    if (idx < this.draft!.attachedUnassignedFiles.length) {
                        this.draft!.attachedUnassignedFiles.splice(idx, 1);
                    } else {
                        const pendingIdx = idx - this.draft!.attachedUnassignedFiles.length;
                        this.draft!.pendingFiles.splice(pendingIdx, 1);
                    }
                    this.renderAttachments();
                    this.syncDraftMutations();
                }
            });
        });
    }

    private renderBankTransactions(): void {
        if (!this.bankTxGalleryEl || !this.draft) return;

        if (this.draft.attachedBankTransactions.length === 0) {
            this.bankTxGalleryEl.innerHTML = `<span class="text-xs text-muted">Ingen bankhändelse kopplad</span>`;
            return;
        }

        this.bankTxGalleryEl.innerHTML = this.draft.attachedBankTransactions.map((item, idx) => {
            const dateId = item.transaction.dateId || item.transaction.valueDateId;
            const dateStr = dateId ? dateStringFromDateNumber(dateId) : '';
            const amountStr = getCurrencyString(Number(item.transaction.amount || 0));
            const text = item.transaction.text || '';

            return `
                <div class="workflow-bank-pill">
                    <span class="bank-pill-icon">🏦</span>
                    <div class="bank-pill-text">
                        <strong>${amountStr}</strong> · <span>${dateStr}</span> · <span class="text-muted">${text}</span>
                    </div>
                    <button type="button" class="btn-remove-bank-tx" data-idx="${idx}" data-write-action>&times;</button>
                </div>
            `;
        }).join('');

        const removeBtns = this.bankTxGalleryEl.querySelectorAll('.btn-remove-bank-tx');
        removeBtns.forEach(btn => {
            btn.addEventListener(HTTP_EVENT_CLICK, (e) => {
                e.stopPropagation();
                if (this.isReadOnly()) return;
                const idx = parseInt((e.currentTarget as HTMLElement).getAttribute('data-idx') || '-1', 10);
                if (idx >= 0) {
                    this.draft!.attachedBankTransactions.splice(idx, 1);
                    this.render();
                    this.bindEvents();
                    this.syncDraftMutations();
                    this.updateDraftSummary();
                }
            });
        });
    }

    public updateDraftSummary(): void {
        if (!this.draftSummaryEl || !this.draft) return;

        const rowsHtml = this.draft.mutations.map(m => {
            if (!m.accountNumber && !m.debit && !m.credit) return '';
            const accObj = this.accounts.find(a => a.number === m.accountNumber);
            const accName = accObj ? accObj.name : '';
            const debitStr = m.debit > 0 ? (m.debit / 100).toFixed(2).replace('.', ',') + ' kr' : '';
            const creditStr = m.credit > 0 ? (m.credit / 100).toFixed(2).replace('.', ',') + ' kr' : '';

            return `
                <tr>
                    <td class="font-mono text-bold">${m.accountNumber || '-'}</td>
                    <td>${accName || '-'}</td>
                    <td class="text-right text-success font-mono">${debitStr}</td>
                    <td class="text-right text-danger font-mono">${creditStr}</td>
                </tr>
            `;
        }).join('');

        const totalDebitKr = (this.draft.totalDebit / 100).toFixed(2).replace('.', ',');
        const totalCreditKr = (this.draft.totalCredit / 100).toFixed(2).replace('.', ',');
        const isBalanced = this.draft.isBalanced;

        this.draftSummaryEl.innerHTML = `
            <table class="table draft-review-table">
                <thead>
                    <tr>
                        <th class="draft-col-account">${I18n.t('ACCOUNT')}</th>
                        <th>${I18n.t('ACCOUNTS')}</th>
                        <th class="text-right draft-col-amount">${I18n.t('DEBIT')}</th>
                        <th class="text-right draft-col-amount">${I18n.t('CREDIT')}</th>
                    </tr>
                </thead>
                <tbody>
                    ${rowsHtml || `<tr><td colspan="4" class="text-center text-muted py-2">Fyll i fälten ovan för att skapa bokföringsposten</td></tr>`}
                </tbody>
                <tfoot>
                    <tr class="draft-totals-row">
                        <td colspan="2" class="text-bold">${I18n.t('SUM_DEBIT')} / ${I18n.t('SUM_CREDIT')}</td>
                        <td class="text-right text-bold font-mono">${totalDebitKr} kr</td>
                        <td class="text-right text-bold font-mono">${totalCreditKr} kr</td>
                    </tr>
                </tfoot>
            </table>
            <div class="draft-review-status flex-between mt-2">
                <div class="balance-indicator ${isBalanced ? 'balanced' : 'unbalanced'}">
                    ${isBalanced ? `<span>✓ ${I18n.t('BALANCED')}</span>` : `<span>! ${I18n.t('UNBALANCED')}</span>`}
                </div>
                ${(this.sellerOrigin === 'eu' && this.euType !== 'foreign_vat') || (this.sellerOrigin === 'outside_eu' && this.outsideEuType === 'services') ? `
                    <div class="text-xs text-muted">${I18n.t('REVERSE_CHARGE_INFO')}</div>
                ` : (this.sellerOrigin === 'outside_eu' && this.outsideEuType === 'goods') ? `
                    <div class="text-xs text-muted">${I18n.t('IMPORT_GOODS_INFO')}</div>
                ` : ''}
            </div>
        `;
    }
}
