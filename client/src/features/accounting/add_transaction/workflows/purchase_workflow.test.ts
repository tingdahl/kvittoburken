import { describe, it, expect, vi, beforeEach } from "vitest";
import { PurchaseWorkflow } from "./purchase_workflow.js";
import { TransactionDraft } from "../transaction_draft.js";
import { I18n } from "../../../../core/i18n.js";

describe("PurchaseWorkflow", () => {
    let mockAccountingManager: any;
    let mockBankingManager: any;

    beforeEach(() => {
        I18n.setTranslations({
            WORKFLOW_PURCHASE: "Inköp & Kvitto",
            WORKFLOW_PURCHASE_DESC: "Bokför inköp, leverantörsfakturor och kvitton",
            TRANSACTION_DATE: "Bokföringsdatum",
            SUPPLIER_OR_DESC: "Leverantör / Text",
            SELLER_ORIGIN: "Leverantörens hemvist",
            SELLER_SWEDEN: "Sverige",
            SELLER_EU: "Inom EU",
            SELLER_OUTSIDE_EU: "Utanför EU",
            TOTAL_AMOUNT_GROSS: "Totalt belopp (inkl. moms)",
            TOTAL_AMOUNT_EXCL_VAT: "Fakturabelopp (exkl. moms)",
            TOTAL_AMOUNT_INCL_FOREIGN_VAT: "Totalt fakturabelopp (inkl. utländsk moms)",
            VAT_RATE: "Momssats",
            EXPENSE_ACCOUNT: "Kostnadskonto",
            PAYMENT_METHOD: "Betalsätt",
            PAYMENT_METHOD_BANK: "Företagskonto (1930)",
            PAYMENT_METHOD_PRIVATE_EXPENSE: "Eget utlägg (2893 / 2018)",
            PAYMENT_METHOD_CASH: "Kassa (1910)",
            PAYMENT_METHOD_SUPPLIER_INVOICE: "Leverantörsskuld / Obetald (2440)",
            PAYMENT_METHOD_OTHER: "Annat konto",
            VAT_25: "25 %",
            VAT_12: "12 %",
            VAT_6: "6 %",
            VAT_0: "0 % (Momsfritt)",
            VAT_CUSTOM: "Anpassad moms",
            ERROR_DATE_REQUIRED: "Bokföringsdatum krävs.",
            ERROR_INVALID_DATE: "Ogiltigt bokföringsdatum.",
            ERROR_INVALID_AMOUNT: "Ange ett giltigt belopp större än 0.",
            ERROR_SELECT_EXPENSE_ACCOUNT: "Välj ett giltigt kostnadskonto.",
            ERROR_SELECT_PAYMENT_ACCOUNT: "Välj ett giltigt betalkonto.",
            ERROR_NOT_BALANCED: "Verifikationen är inte i balans.",
            BALANCED: "I balans",
            UNBALANCED: "Obalanserad",
        });

        mockBankingManager = {
            getAccounts: vi.fn().mockResolvedValue([
                {
                    accountId: 1,
                    bankName: "Handelsbanken",
                    accountName: "Företagskonto",
                    accountingAccountNumber: 1930,
                    transactions: [],
                },
            ]),
        };

        mockAccountingManager = {
            getChartOfAccounts: vi.fn().mockResolvedValue([
                { number: 1930, name: "Företagskonto" },
                { number: 2640, name: "Ingående moms" },
                { number: 2645, name: "Beräknad ingående moms utland" },
                { number: 2614, name: "Utgående moms EU tjänst" },
                { number: 2624, name: "Utgående moms utanför EU tjänst" },
                { number: 5410, name: "Förbrukningsinventarier" },
                { number: 4515, name: "Inköp varor EU" },
                { number: 4535, name: "Inköp tjänster EU" },
                { number: 4545, name: "Inköp tjänster utanför EU" },
                { number: 4598, name: "Justering omvänd moms" },
            ]),
            getSettings: vi.fn().mockResolvedValue({ lockedUntilDateId: 0 }),
            companyManager: {
                getBankingManager: vi.fn().mockReturnValue(mockBankingManager),
                getFilesManager: vi.fn().mockReturnValue({
                    getUnassignedFiles: vi.fn().mockResolvedValue([]),
                }),
            },
        };
    });

    it("calculates domestic Swedish 25% VAT and generates balanced mutations", () => {
        const workflow = new PurchaseWorkflow(mockAccountingManager);
        const draft = new TransactionDraft();
        workflow.setDraft(draft);
        draft.date = "2026-09-01";
        draft.description = "Kontorsmaterial";

        workflow.sellerOrigin = 'se';
        workflow.grossAmountCents = 125000; // 1 250,00 kr gross
        workflow.vatRate = 25;
        workflow.expenseAccountNumber = 5410;
        workflow.paymentMethod = 'bank';

        const { vatCents, netCents } = workflow.calculateVatAndNet();
        expect(vatCents).toBe(25000); // 250 kr
        expect(netCents).toBe(100000); // 1 000 kr

        workflow.syncDraftMutations();

        expect(draft.mutations).toHaveLength(3);
        // Expense debit
        expect(draft.mutations[0]).toEqual(expect.objectContaining({
            accountNumber: 5410,
            debit: 100000,
            credit: 0
        }));
        // VAT debit (2640)
        expect(draft.mutations[1]).toEqual(expect.objectContaining({
            accountNumber: 2640,
            debit: 25000,
            credit: 0
        }));
        // Bank credit (1930)
        expect(draft.mutations[2]).toEqual(expect.objectContaining({
            accountNumber: 1930,
            debit: 0,
            credit: 125000
        }));

        expect(draft.totalDebit).toBe(125000);
        expect(draft.totalCredit).toBe(125000);
        expect(draft.isBalanced).toBe(true);

        const validation = workflow.validate();
        expect(validation.valid).toBe(true);
    });

    it("calculates domestic Swedish 12% and 6% VAT properly", () => {
        const workflow = new PurchaseWorkflow(mockAccountingManager);

        workflow.sellerOrigin = 'se';
        workflow.grossAmountCents = 11200; // 112 kr
        workflow.vatRate = 12;
        const res12 = workflow.calculateVatAndNet();
        expect(res12.vatCents).toBe(1200); // 12 kr
        expect(res12.netCents).toBe(10000); // 100 kr

        workflow.grossAmountCents = 10600; // 106 kr
        workflow.vatRate = 6;
        const res6 = workflow.calculateVatAndNet();
        expect(res6.vatCents).toBe(600); // 6 kr
        expect(res6.netCents).toBe(10000); // 100 kr
    });

    it("handles EU reverse charge for services with Bokio offset (5420, 4535, 4598, 2645, 2614, 1930)", () => {
        const workflow = new PurchaseWorkflow(mockAccountingManager);
        const draft = new TransactionDraft();
        workflow.setDraft(draft);
        draft.date = "2026-09-01";
        draft.description = "EU SaaS Subscription";

        workflow.sellerOrigin = 'eu';
        workflow.euType = 'services';
        workflow.grossAmountCents = 100000; // 1 000 kr invoice amount
        workflow.expenseAccountNumber = 5420; // Programvaror (user's chosen account)
        workflow.paymentMethod = 'bank';

        const { vatCents, netCents, calculatedReverseVatCents } = workflow.calculateVatAndNet();
        expect(vatCents).toBe(0);
        expect(netCents).toBe(100000);
        expect(calculatedReverseVatCents).toBe(25000); // 25% of 1000 kr

        workflow.syncDraftMutations();

        // 6 mutations: Expense (5420), Base 4535, Offset 4598, Debit VAT 2645, Credit VAT 2614, Payment 1930
        expect(draft.mutations).toHaveLength(6);
        expect(draft.mutations[0]).toEqual(expect.objectContaining({
            accountNumber: 5420,
            debit: 100000,
            credit: 0
        }));
        expect(draft.mutations[1]).toEqual(expect.objectContaining({
            accountNumber: 4535,
            debit: 100000,
            credit: 0
        }));
        expect(draft.mutations[2]).toEqual(expect.objectContaining({
            accountNumber: 4598,
            debit: 0,
            credit: 100000
        }));
        expect(draft.mutations[3]).toEqual(expect.objectContaining({
            accountNumber: 2645,
            debit: 25000,
            credit: 0
        }));
        expect(draft.mutations[4]).toEqual(expect.objectContaining({
            accountNumber: 2614,
            debit: 0,
            credit: 25000
        }));
        expect(draft.mutations[5]).toEqual(expect.objectContaining({
            accountNumber: 1930,
            debit: 0,
            credit: 100000
        }));

        expect(draft.totalDebit).toBe(225000);
        expect(draft.totalCredit).toBe(225000);
        expect(draft.isBalanced).toBe(true);
    });

    it("handles EU reverse charge for goods with Bokio offset (5410, 4515, 4598, 2645, 2614, 1930)", () => {
        const workflow = new PurchaseWorkflow(mockAccountingManager);
        const draft = new TransactionDraft();
        workflow.setDraft(draft);
        draft.date = "2026-09-01";
        draft.description = "EU Hardware Purchase";

        workflow.sellerOrigin = 'eu';
        workflow.euType = 'goods';
        workflow.grossAmountCents = 200000; // 2 000 kr invoice amount
        workflow.expenseAccountNumber = 5410; // Förbrukningsinventarier (user's chosen account)
        workflow.paymentMethod = 'bank';

        const { vatCents, netCents, calculatedReverseVatCents } = workflow.calculateVatAndNet();
        expect(vatCents).toBe(0);
        expect(netCents).toBe(200000);
        expect(calculatedReverseVatCents).toBe(50000); // 25% of 2000 kr

        workflow.syncDraftMutations();

        // 6 mutations: Expense 5410, Base 4515, Offset 4598, Debit VAT 2645, Credit VAT 2614, Payment 1930
        expect(draft.mutations).toHaveLength(6);
        expect(draft.mutations[0]).toEqual(expect.objectContaining({
            accountNumber: 5410,
            debit: 200000,
            credit: 0
        }));
        expect(draft.mutations[1]).toEqual(expect.objectContaining({
            accountNumber: 4515,
            debit: 200000,
            credit: 0
        }));
        expect(draft.mutations[2]).toEqual(expect.objectContaining({
            accountNumber: 4598,
            debit: 0,
            credit: 200000
        }));
        expect(draft.mutations[3]).toEqual(expect.objectContaining({
            accountNumber: 2645,
            debit: 50000,
            credit: 0
        }));
        expect(draft.mutations[4]).toEqual(expect.objectContaining({
            accountNumber: 2614,
            debit: 0,
            credit: 50000
        }));
        expect(draft.mutations[5]).toEqual(expect.objectContaining({
            accountNumber: 1930,
            debit: 0,
            credit: 200000
        }));

        expect(draft.totalDebit).toBe(450000);
        expect(draft.totalCredit).toBe(450000);
        expect(draft.isBalanced).toBe(true);
    });

    it("handles EU purchases with foreign VAT (no reverse charge generated)", () => {
        const workflow = new PurchaseWorkflow(mockAccountingManager);
        const draft = new TransactionDraft();
        workflow.setDraft(draft);
        draft.date = "2026-09-01";
        draft.description = "Hotel in Berlin";

        workflow.sellerOrigin = 'eu';
        workflow.euType = 'foreign_vat';
        workflow.grossAmountCents = 150000; // 1 500 kr
        workflow.expenseAccountNumber = 5831; // Kost och logi
        workflow.paymentMethod = 'bank';

        const { vatCents, calculatedReverseVatCents } = workflow.calculateVatAndNet();
        expect(vatCents).toBe(0);
        expect(calculatedReverseVatCents).toBe(0);

        workflow.syncDraftMutations();

        // 2 mutations: Expense (5831) and Bank (1930)
        expect(draft.mutations).toHaveLength(2);
        expect(draft.mutations[0]).toEqual(expect.objectContaining({
            accountNumber: 5831,
            debit: 150000,
            credit: 0
        }));
        expect(draft.mutations[1]).toEqual(expect.objectContaining({
            accountNumber: 1930,
            debit: 0,
            credit: 150000
        }));
        expect(draft.isBalanced).toBe(true);
    });

    it("handles Outside EU reverse charge for services (5420, 4545, 4598, 2645, 2624, 1930)", () => {
        const workflow = new PurchaseWorkflow(mockAccountingManager);
        const draft = new TransactionDraft();
        workflow.setDraft(draft);
        draft.date = "2026-09-01";
        draft.description = "US Cloud Services";

        workflow.sellerOrigin = 'outside_eu';
        workflow.outsideEuType = 'services';
        workflow.grossAmountCents = 50000; // 500 kr
        workflow.expenseAccountNumber = 5420;
        workflow.paymentMethod = 'bank';

        const { calculatedReverseVatCents } = workflow.calculateVatAndNet();
        expect(calculatedReverseVatCents).toBe(12500); // 125 kr

        workflow.syncDraftMutations();

        expect(draft.mutations).toHaveLength(6);
        expect(draft.mutations[0].accountNumber).toBe(5420);
        expect(draft.mutations[1].accountNumber).toBe(4545);
        expect(draft.mutations[2].accountNumber).toBe(4598);
        expect(draft.mutations[3].accountNumber).toBe(2645);
        expect(draft.mutations[4].accountNumber).toBe(2624);
        expect(draft.mutations[5].accountNumber).toBe(1930);

        expect(draft.totalDebit).toBe(112500);
        expect(draft.totalCredit).toBe(112500);
        expect(draft.isBalanced).toBe(true);
    });

    it("handles Outside EU goods import: pure supplier invoice without VAT", () => {
        const workflow = new PurchaseWorkflow(mockAccountingManager);
        const draft = new TransactionDraft();
        workflow.setDraft(draft);
        draft.date = "2026-09-01";
        draft.description = "US Electronics Import";

        workflow.sellerOrigin = 'outside_eu';
        workflow.outsideEuType = 'goods';
        workflow.grossAmountCents = 80000; // 800 kr
        workflow.expenseAccountNumber = 5410;
        workflow.paymentMethod = 'bank';

        const { vatCents, calculatedReverseVatCents } = workflow.calculateVatAndNet();
        expect(vatCents).toBe(0);
        expect(calculatedReverseVatCents).toBe(0);

        workflow.syncDraftMutations();

        expect(draft.mutations).toHaveLength(2);
        expect(draft.mutations[0].accountNumber).toBe(5410);
        expect(draft.mutations[1].accountNumber).toBe(1930);
        expect(draft.isBalanced).toBe(true);
    });

    it("initializes from context with bank transactions", () => {
        const workflow = new PurchaseWorkflow(mockAccountingManager);
        const draft = new TransactionDraft();

        workflow.initFromContext({
            bankTransactions: [
                {
                    accountId: 1,
                    accountName: "Företagskonto",
                    bankName: "Handelsbanken",
                    transaction: {
                        transactionId: 42,
                        amount: -45000, // -450 kr withdrawal
                        text: "Kjell & Co",
                        dateId: 20260901,
                    }
                }
            ]
        }, draft);

        expect(draft.date).toBe("2026-09-01");
        expect(draft.description).toBe("Kjell & Co");
        expect(workflow.grossAmountCents).toBe(45000);
        expect(workflow.paymentMethod).toBe("bank");
        expect(draft.attachedBankTransactions).toHaveLength(1);
    });

    it("initializes from context with attached documents", () => {
        const workflow = new PurchaseWorkflow(mockAccountingManager);
        const draft = new TransactionDraft();

        workflow.initFromContext({
            attachedFiles: [
                {
                    fileId: 101,
                    name: "kvitto_lunch_2026.pdf"
                }
            ]
        }, draft);

        expect(draft.description).toBe("kvitto_lunch_2026");
        expect(draft.attachedUnassignedFiles).toHaveLength(1);
    });

    it("renders attached files and bank transactions immediately on mount and across re-renders", async () => {
        const container = document.createElement("div");
        const workflow = new PurchaseWorkflow(mockAccountingManager);
        const draft = new TransactionDraft();

        workflow.initFromContext({
            attachedFiles: [
                {
                    fileId: 101,
                    name: "kvitto_lunch_2026.pdf",
                }
            ],
            bankTransactions: [
                {
                    accountId: 1,
                    accountName: "Företagskonto",
                    bankName: "SEB",
                    transaction: {
                        transactionId: 77,
                        text: "Lunchrestaurang",
                        amount: -25000,
                        dateId: 20260901,
                    }
                }
            ]
        }, draft);

        await workflow.mount(container, draft, () => {});

        const attachGallery = container.querySelector("#pw-attachments-gallery");
        expect(attachGallery?.textContent).toContain("kvitto_lunch_2026.pdf");

        const bankGallery = container.querySelector("#pw-bank-tx-gallery");
        expect(bankGallery?.textContent).toContain("Lunchrestaurang");

        // Trigger a re-render by switching seller origin and ensure attachment remains rendered
        const euBtn = container.querySelector('.origin-pill-btn[data-origin="eu"]') as HTMLButtonElement | null;
        expect(euBtn).not.toBeNull();
        euBtn!.click();

        const attachGalleryAfter = container.querySelector("#pw-attachments-gallery");
        expect(attachGalleryAfter?.textContent).toContain("kvitto_lunch_2026.pdf");
    });

    it("validates invalid draft entries", () => {
        const workflow = new PurchaseWorkflow(mockAccountingManager);
        const draft = new TransactionDraft();
        workflow.setDraft(draft);

        // 1. Missing date
        draft.date = "";
        workflow.grossAmountCents = 1000;
        workflow.syncDraftMutations();
        expect(workflow.validate().valid).toBe(false);

        // 2. Gross <= 0
        draft.date = "2026-09-01";
        workflow.grossAmountCents = 0;
        workflow.syncDraftMutations();
        expect(workflow.validate().valid).toBe(false);

        // 3. No expense account
        workflow.grossAmountCents = 5000;
        workflow.expenseAccountNumber = null;
        workflow.syncDraftMutations();
        expect(workflow.validate().valid).toBe(false);
    });

    it("uses selected owner expense account (e.g. 2893 for AB, 2018 for Enskild firma)", () => {
        const workflow = new PurchaseWorkflow(mockAccountingManager);
        const draft = new TransactionDraft();
        workflow.setDraft(draft);
        draft.date = "2026-09-01";
        draft.description = "Eget utlägg lunch";

        workflow.grossAmountCents = 15000;
        workflow.vatRate = 0;
        workflow.expenseAccountNumber = 5410;
        workflow.paymentMethod = 'private';
        workflow.selectedPrivateAccountNumber = 2893;

        workflow.syncDraftMutations();

        expect(draft.mutations).toHaveLength(2);
        expect(draft.mutations[0]).toEqual(expect.objectContaining({
            accountNumber: 5410,
            debit: 15000,
            credit: 0
        }));
        expect(draft.mutations[1]).toEqual(expect.objectContaining({
            accountNumber: 2893,
            debit: 0,
            credit: 15000
        }));
        expect(draft.isBalanced).toBe(true);
    });

    it("uses chosen bank account when multiple bank accounts exist", () => {
        const workflow = new PurchaseWorkflow(mockAccountingManager);
        const draft = new TransactionDraft();
        workflow.setDraft(draft);
        draft.date = "2026-09-01";
        draft.description = "Inköp konto 1940";

        workflow.bankAccounts = [
            { accountId: 1, bankName: "Handelsbanken", accountingAccountNumber: 1930 },
            { accountId: 2, bankName: "SEB Sparkonto", accountingAccountNumber: 1940 }
        ];
        workflow.selectedBankAccountId = 2;
        workflow.paymentMethod = 'bank';
        workflow.grossAmountCents = 20000;
        workflow.vatRate = 0;
        workflow.expenseAccountNumber = 5410;

        workflow.syncDraftMutations();

        expect(draft.mutations[1]).toEqual(expect.objectContaining({
            accountNumber: 1940,
            debit: 0,
            credit: 20000
        }));
        expect(draft.isBalanced).toBe(true);
    });

    it("preserves user-selected expense account across EU origin and type switches", () => {
        const workflow = new PurchaseWorkflow(mockAccountingManager);
        const draft = new TransactionDraft();
        workflow.setDraft(draft);

        // User chooses 5420 (Programvaror)
        workflow.expenseAccountNumber = 5420;
        workflow.amountInclVatCents = 100000;
        workflow.amountExclVatCents = 100000;

        // Switch to EU services
        workflow.sellerOrigin = 'eu';
        workflow.euType = 'services';
        workflow.syncDraftMutations();
        expect(draft.mutations[0].accountNumber).toBe(5420);
        expect(draft.mutations[1].accountNumber).toBe(4535); // Base for services (Ruta 21)
        expect(draft.mutations[2].accountNumber).toBe(4598); // Offset
        expect(draft.mutations[4].accountNumber).toBe(2614); // 2614 for EU services

        // Switch to EU goods
        workflow.euType = 'goods';
        workflow.syncDraftMutations();
        expect(draft.mutations[0].accountNumber).toBe(5420); // Still 5420!
        expect(draft.mutations[1].accountNumber).toBe(4515); // Base for goods (Ruta 20)
        expect(draft.mutations[2].accountNumber).toBe(4598); // Offset
        expect(draft.mutations[4].accountNumber).toBe(2614); // 2614 for EU goods

        // Switch to EU foreign VAT
        workflow.euType = 'foreign_vat';
        workflow.syncDraftMutations();
        expect(draft.mutations[0].accountNumber).toBe(5420); // Still 5420!
        expect(draft.mutations).toHaveLength(2); // No reverse VAT rows
    });

    it("has separate fields for amount with and without VAT, toggling visibility and keeping values independent", async () => {
        const workflow = new PurchaseWorkflow(mockAccountingManager);
        const container = document.createElement('div');
        const draft = new TransactionDraft();
        await workflow.mount(container, draft);

        const inclGroup = container.querySelector('#pw-amount-incl-vat-group') as HTMLElement;
        const exclGroup = container.querySelector('#pw-amount-excl-vat-group') as HTMLElement;
        const inclInput = container.querySelector('#pw-amount-incl-vat') as HTMLInputElement;

        // Default Sweden: inclGroup is visible, exclGroup is hidden
        expect(inclGroup.classList.contains('hidden')).toBe(false);
        expect(exclGroup.classList.contains('hidden')).toBe(true);

        // Enter 8999 into Sweden VAT-inclusive field
        inclInput.value = "8999,00";
        inclInput.dispatchEvent(new Event('input'));
        expect(workflow.amountInclVatCents).toBe(899900);
        expect(workflow.grossAmountCents).toBe(899900);

        // Switch to EU (reverse charge services)
        const euBtn = container.querySelector('button[data-origin="eu"]') as HTMLButtonElement;
        euBtn.click();

        // Now exclGroup is visible, inclGroup is hidden
        const newInclGroup = container.querySelector('#pw-amount-incl-vat-group') as HTMLElement;
        const newExclGroup = container.querySelector('#pw-amount-excl-vat-group') as HTMLElement;
        const newExclInput = container.querySelector('#pw-amount-excl-vat') as HTMLInputElement;
        expect(newInclGroup.classList.contains('hidden')).toBe(true);
        expect(newExclGroup.classList.contains('hidden')).toBe(false);
        // Excl input is empty / 0, not polluted with the 8999 from Sweden
        expect(newExclInput.value).toBe('');
        expect(workflow.grossAmountCents).toBe(0);

        // Enter 7000 into EU net field
        newExclInput.value = "7000,00";
        newExclInput.dispatchEvent(new Event('input'));
        expect(workflow.amountExclVatCents).toBe(700000);
        expect(workflow.grossAmountCents).toBe(700000);

        // Switch to EU foreign VAT
        const foreignVatRadio = container.querySelector('input[value="foreign_vat"]') as HTMLInputElement;
        foreignVatRadio.checked = true;
        foreignVatRadio.dispatchEvent(new Event('change'));

        // Foreign VAT is inclusive mode -> inclGroup visible, exclGroup hidden
        expect(newInclGroup.classList.contains('hidden')).toBe(false);
        expect(newExclGroup.classList.contains('hidden')).toBe(true);
        expect(workflow.grossAmountCents).toBe(899900); // Preserved original incl-VAT amount

        // Switch back to Sweden
        const seBtn = container.querySelector('button[data-origin="se"]') as HTMLButtonElement;
        seBtn.click();
        const seInclGroup = container.querySelector('#pw-amount-incl-vat-group') as HTMLElement;
        const seExclGroup = container.querySelector('#pw-amount-excl-vat-group') as HTMLElement;
        expect(seInclGroup.classList.contains('hidden')).toBe(false);
        expect(seExclGroup.classList.contains('hidden')).toBe(true);
        expect(workflow.grossAmountCents).toBe(899900); // Still 899900!
    });

    it("clears amountInclVatCents and amountExclVatCents when reset while unmounted", () => {
        const workflow = new PurchaseWorkflow(mockAccountingManager);
        workflow.sellerOrigin = 'se';
        workflow.amountInclVatCents = 247100;
        workflow.amountExclVatCents = 197680;
        workflow.vatRate = 6;
        workflow.customVatAmountCents = 1234;

        workflow.unmount();
        workflow.reset();

        expect(workflow.amountInclVatCents).toBe(0);
        expect(workflow.amountExclVatCents).toBe(0);
        expect(workflow.vatRate).toBe(25);
        expect(workflow.customVatAmountCents).toBe(0);
    });
});
