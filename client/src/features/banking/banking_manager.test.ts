import { describe, it, expect, vi, beforeEach } from "vitest";
import { BankingManager } from "./banking_manager.js";
import { banking, common } from "../../proto/compiled_proto.js";
import { CacheSync, CACHE_DOMAIN_ACCOUNTING, CACHE_ENTITY_TRANSACTION } from "../../core/cache_sync.js";
import {
    HEADER_CONTENT_TYPE,
    HEADER_AUTHORIZATION,
    CONTENT_TYPE_PROTOBUF,
    CONTENT_TYPE_JSON,
    HTTP_METHOD_POST,
    HTTP_METHOD_PUT,
    HTTP_METHOD_DELETE,
    HTTP_STATUS_UNPROCESSABLE_ENTITY,
} from "../../core/common.js";

describe("BankingManager", () => {
    let mockCompanyManager: any;
    let bankingManager: BankingManager;

    beforeEach(() => {
        mockCompanyManager = {
            getCompanyId: vi.fn().mockReturnValue("123"),
            getCurrency: vi.fn().mockReturnValue("SEK"),
            setAuthorizationHeaders: vi.fn().mockImplementation(async (h: Record<string, string>) => {
                return { ...h, [HEADER_AUTHORIZATION]: "Bearer test-token" };
            }),
        };
        bankingManager = new BankingManager(mockCompanyManager);
    });

    it("creates a bank account with company currency", async () => {
        const createdAccountProto = banking.BankAccountProto.create({
            accountId: 0,
            bankName: "Handelsbanken",
            accountName: "Företagskonto",
            clearingNumber: "6846",
            accountNumber: "470373628",
            currency: "SEK",
            accountingAccountNumber: 1930,
        });
        const encodedCreated = banking.BankAccountProto.encode(createdAccountProto).finish();

        const emptyBanking = banking.BankingProto.create({ accounts: [createdAccountProto] });
        const encodedBanking = banking.BankingProto.encode(emptyBanking).finish();

        const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async (url: any, options: any) => {
            if (String(url).includes("/banking/accounts")) {
                expect(options.method).toBe(HTTP_METHOD_POST);
                expect(options.headers[HEADER_CONTENT_TYPE]).toBe(CONTENT_TYPE_PROTOBUF);
                expect(options.headers[HEADER_AUTHORIZATION]).toBe("Bearer test-token");

                // Verify encoded body
                const decodedBody = banking.CreateBankAccountRequestProto.decode(new Uint8Array(options.body));
                expect(decodedBody.bankName).toBe("Handelsbanken");
                expect(decodedBody.currency).toBe("SEK");
                expect(decodedBody.accountingAccountNumber).toBe(1930);

                return new Response(encodedCreated as unknown as BodyInit, {
                    status: 201,
                    headers: { [HEADER_CONTENT_TYPE]: CONTENT_TYPE_PROTOBUF },
                });
            }
            if (String(url).includes("/banking")) {
                return new Response(JSON.stringify({ url: "https://signed.url/data" }), {
                    status: 200,
                    headers: { [HEADER_CONTENT_TYPE]: CONTENT_TYPE_JSON },
                });
            }
            if (String(url).includes("signed.url")) {
                return new Response(encodedBanking as unknown as BodyInit, {
                    status: 200,
                });
            }
            return new Response("Not found", { status: 404 });
        });

        const created = await bankingManager.createAccount({
            bankName: "Handelsbanken",
            accountName: "Företagskonto",
            clearingNumber: "6846",
            accountNumber: "470373628",
            accountingAccountNumber: 1930,
        });

        expect(created.bankName).toBe("Handelsbanken");
        expect(created.accountId).toBe(0);
        fetchSpy.mockRestore();
    });

    it("updates a bank account sending company currency", async () => {
        const updatedAccountProto = banking.BankAccountProto.create({
            accountId: 1,
            bankName: "SEB",
            accountName: "Sparkonto",
            clearingNumber: "5000",
            accountNumber: "1234567",
            currency: "SEK",
            accountingAccountNumber: 1940,
        });
        const encodedUpdated = banking.BankAccountProto.encode(updatedAccountProto).finish();

        const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async (url: any, options: any) => {
            if (String(url).includes("/banking/accounts/1")) {
                expect(options.method).toBe(HTTP_METHOD_PUT);
                expect(options.headers[HEADER_CONTENT_TYPE]).toBe(CONTENT_TYPE_PROTOBUF);

                const decodedBody = banking.UpdateBankAccountRequestProto.decode(new Uint8Array(options.body));
                expect(decodedBody.bankName).toBe("SEB");
                expect(decodedBody.currency).toBe("SEK");
                expect(decodedBody.accountingAccountNumber).toBe(1940);

                return new Response(encodedUpdated as unknown as BodyInit, {
                    status: 200,
                    headers: { [HEADER_CONTENT_TYPE]: CONTENT_TYPE_PROTOBUF },
                });
            }
            if (String(url).includes("/banking")) {
                return new Response(JSON.stringify({ url: "https://signed.url/data" }), {
                    status: 200,
                });
            }
            if (String(url).includes("signed.url")) {
                return new Response(new Uint8Array(0) as unknown as BodyInit, { status: 200 });
            }
            return new Response("Not found", { status: 404 });
        });

        const updated = await bankingManager.updateAccount(1, {
            bankName: "SEB",
            accountName: "Sparkonto",
            clearingNumber: "5000",
            accountNumber: "1234567",
            accountingAccountNumber: 1940,
        });

        expect(updated.bankName).toBe("SEB");
        expect(updated.accountId).toBe(1);
        fetchSpy.mockRestore();
    });

    it("deletes a bank account", async () => {
        let deleteCalled = false;
        const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async (url: any, options: any) => {
            if (String(url).includes("/banking/accounts/2") && options.method === HTTP_METHOD_DELETE) {
                deleteCalled = true;
                return new Response(null, { status: 200 });
            }
            if (String(url).includes("/banking")) {
                return new Response(JSON.stringify({ url: "https://signed.url/data" }), {
                    status: 200,
                });
            }
            if (String(url).includes("signed.url")) {
                return new Response(new Uint8Array(0) as unknown as BodyInit, { status: 200 });
            }
            return new Response("Not found", { status: 404 });
        });

        await bankingManager.deleteAccount(2);
        expect(deleteCalled).toBe(true);
        fetchSpy.mockRestore();
    });

    it("throws error with translated key on 422 ApiError", async () => {
        const apiError = common.ApiError.create({
            errorKey: "ERROR_ACCOUNTING_ACCOUNT_ALREADY_LINKED",
            error: "Account already linked",
        });
        const encodedError = common.ApiError.encode(apiError).finish();

        const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async (url: any) => {
            if (String(url).includes("/banking/accounts")) {
                return new Response(encodedError as unknown as BodyInit, {
                    status: HTTP_STATUS_UNPROCESSABLE_ENTITY,
                    headers: { [HEADER_CONTENT_TYPE]: CONTENT_TYPE_PROTOBUF },
                });
            }
            return new Response("Not found", { status: 404 });
        });

        await expect(bankingManager.createAccount({
            bankName: "Nordea",
            accountName: "Huvudkonto",
            clearingNumber: "3000",
            accountNumber: "111222333",
            accountingAccountNumber: 1930,
        })).rejects.toThrow("ERROR_ACCOUNTING_ACCOUNT_ALREADY_LINKED");

        fetchSpy.mockRestore();
    });

    it("fetches and returns only unassociated transactions", async () => {
        const bankingProto = banking.BankingProto.create({
            accounts: [
                {
                    accountId: 0,
                    bankName: "Handelsbanken",
                    accountName: "Företagskonto",
                    transactions: [
                        {
                            transactionId: 1,
                            dateId: 20260810,
                            amount: 50000,
                            text: "Inbetalning kund",
                            transactionIds: [101], // Associated!
                        },
                        {
                            transactionId: 2,
                            dateId: 20260815,
                            amount: -12000,
                            text: "Köp dator",
                            transactionIds: [], // Unassociated!
                        },
                    ],
                },
                {
                    accountId: 1,
                    bankName: "SEB",
                    accountName: "Skattekonto",
                    transactions: [
                        {
                            transactionId: 3,
                            dateId: 20260820,
                            amount: -5000,
                            text: "Avgift",
                            // No transactionIds field -> Unassociated!
                        },
                    ],
                },
            ],
        });
        const encoded = banking.BankingProto.encode(bankingProto).finish();

        const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async (url: any) => {
            if (String(url).includes("/banking")) {
                return new Response(JSON.stringify({ url: "https://signed.url/data" }), {
                    status: 200,
                    headers: { [HEADER_CONTENT_TYPE]: CONTENT_TYPE_JSON },
                });
            }
            if (String(url).includes("signed.url")) {
                return new Response(encoded as unknown as BodyInit, { status: 200 });
            }
            return new Response("Not found", { status: 404 });
        });

        const unassociated = await bankingManager.getUnassociatedTransactions();
        expect(unassociated).toHaveLength(2);
        // Sorted descending by date
        expect(unassociated[0].transaction.transactionId).toBe(3);
        expect(unassociated[0].accountId).toBe(1);
        expect(unassociated[1].transaction.transactionId).toBe(2);
        expect(unassociated[1].accountId).toBe(0);

        fetchSpy.mockRestore();
    });

    it("adds transactions to a bank account", async () => {
        let addCalled = false;
        const respTransactions = [
            banking.BankTransactionProto.create({
                transactionId: 1,
                dateId: 20260801,
                amount: 15000,
                text: "Swish inbetalning",
            }),
        ];
        const respProto = banking.AddBankTransactionsRequestProto.create({
            transactions: respTransactions,
        });
        const encodedResp = banking.AddBankTransactionsRequestProto.encode(respProto).finish();

        const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async (url: any, options: any) => {
            if (String(url).includes("/banking/accounts/0/transactions")) {
                expect(options.method).toBe(HTTP_METHOD_POST);
                expect(options.headers[HEADER_CONTENT_TYPE]).toBe(CONTENT_TYPE_PROTOBUF);
                const decoded = banking.AddBankTransactionsRequestProto.decode(new Uint8Array(options.body));
                expect(decoded.transactions).toHaveLength(1);
                expect(decoded.transactions[0].text).toBe("Swish inbetalning");
                addCalled = true;
                return new Response(encodedResp as unknown as BodyInit, {
                    status: 201,
                    headers: { [HEADER_CONTENT_TYPE]: CONTENT_TYPE_PROTOBUF },
                });
            }
            if (String(url).includes("/banking")) {
                return new Response(JSON.stringify({ url: "https://signed.url/data" }), {
                    status: 200,
                    headers: { [HEADER_CONTENT_TYPE]: CONTENT_TYPE_JSON },
                });
            }
            if (String(url).includes("signed.url")) {
                return new Response(new Uint8Array(0) as unknown as BodyInit, { status: 200 });
            }
            return new Response("Not found", { status: 404 });
        });

        const added = await bankingManager.addTransactions(0, respTransactions);
        expect(addCalled).toBe(true);
        expect(added).toHaveLength(1);
        expect(added[0].text).toBe("Swish inbetalning");

        fetchSpy.mockRestore();
    });

    it("reconciles bank transactions with accounting transaction", async () => {
        let reconcileCalled = false;
        const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async (url: any, options: any) => {
            if (String(url).includes("/banking/reconcile")) {
                expect(options.method).toBe(HTTP_METHOD_POST);
                expect(options.headers[HEADER_CONTENT_TYPE]).toBe(CONTENT_TYPE_PROTOBUF);
                const decoded = banking.ReconcileTransactionsRequestProto.decode(new Uint8Array(options.body));
                expect(decoded.accountId).toBe(0);
                expect(decoded.bankTransactionIds).toEqual([1, 2]);
                expect(decoded.accountingTransactionIds).toEqual([105]);
                reconcileCalled = true;
                return new Response(new Uint8Array(0) as unknown as BodyInit, { status: 200 });
            }
            if (String(url).includes("/banking")) {
                return new Response(JSON.stringify({ url: "https://signed.url/data" }), {
                    status: 200,
                    headers: { [HEADER_CONTENT_TYPE]: CONTENT_TYPE_JSON },
                });
            }
            if (String(url).includes("signed.url")) {
                return new Response(new Uint8Array(0) as unknown as BodyInit, { status: 200 });
            }
            return new Response("Not found", { status: 404 });
        });

        await bankingManager.reconcile(0, [1, 2], [105]);
        expect(reconcileCalled).toBe(true);
        fetchSpy.mockRestore();
    });

    it("unreconciles bank transactions", async () => {
        let unreconcileCalled = false;
        const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async (url: any, options: any) => {
            if (String(url).includes("/banking/unreconcile")) {
                expect(options.method).toBe(HTTP_METHOD_POST);
                expect(options.headers[HEADER_CONTENT_TYPE]).toBe(CONTENT_TYPE_PROTOBUF);
                const decoded = banking.UnlinkBankTransactionsRequestProto.decode(new Uint8Array(options.body));
                expect(decoded.accountId).toBe(0);
                expect(decoded.bankTransactionIds).toEqual([1]);
                unreconcileCalled = true;
                return new Response(new Uint8Array(0) as unknown as BodyInit, { status: 200 });
            }
            if (String(url).includes("/banking")) {
                return new Response(JSON.stringify({ url: "https://signed.url/data" }), {
                    status: 200,
                    headers: { [HEADER_CONTENT_TYPE]: CONTENT_TYPE_JSON },
                });
            }
            if (String(url).includes("signed.url")) {
                return new Response(new Uint8Array(0) as unknown as BodyInit, { status: 200 });
            }
            return new Response("Not found", { status: 404 });
        });

        await bankingManager.unreconcile(0, [1]);
        expect(unreconcileCalled).toBe(true);
        fetchSpy.mockRestore();
    });

    it("gets bank transactions for a specific accounting transaction", async () => {
        const bankingProto = banking.BankingProto.create({
            accounts: [
                {
                    accountId: 0,
                    bankName: "Handelsbanken",
                    accountName: "Företagskonto",
                    transactions: [
                        {
                            transactionId: 1,
                            amount: 50000,
                            text: "Inbetalning 1",
                            transactionIds: [101, 102],
                        },
                        {
                            transactionId: 2,
                            amount: -12000,
                            text: "Köp 2",
                            transactionIds: [105],
                        },
                    ],
                },
            ],
        });
        const encoded = banking.BankingProto.encode(bankingProto).finish();

        const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async (url: any) => {
            if (String(url).includes("/banking")) {
                return new Response(JSON.stringify({ url: "https://signed.url/data" }), {
                    status: 200,
                    headers: { [HEADER_CONTENT_TYPE]: CONTENT_TYPE_JSON },
                });
            }
            if (String(url).includes("signed.url")) {
                return new Response(encoded as unknown as BodyInit, { status: 200 });
            }
            return new Response("Not found", { status: 404 });
        });

        const linked = await bankingManager.getBankTransactionsForAccountingTransaction(101);
        expect(linked).toHaveLength(1);
        expect(linked[0].transaction.transactionId).toBe(1);
        expect(linked[0].accountId).toBe(0);

        const linked105 = await bankingManager.getBankTransactionsForAccountingTransaction(105);
        expect(linked105).toHaveLength(1);
        expect(linked105[0].transaction.transactionId).toBe(2);

        const unlinked = await bankingManager.getBankTransactionsForAccountingTransaction(999);
        expect(unlinked).toHaveLength(0);

        // Verify selective cache invalidation on accounting transaction events
        // 1. Transaction 999 changes (not linked) -> cache should NOT be invalidated
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_ACCOUNTING, "123", {
            entityType: CACHE_ENTITY_TRANSACTION,
            entityId: 999,
        });
        // Call getBanking without forceRefresh -> should still return cached instance without fetch
        const fetchCallsBefore = fetchSpy.mock.calls.length;
        await bankingManager.getBanking(false);
        expect(fetchSpy.mock.calls.length).toBe(fetchCallsBefore);

        // 2. Transaction 101 changes (linked) -> cache SHOULD be invalidated
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_ACCOUNTING, "123", {
            entityType: CACHE_ENTITY_TRANSACTION,
            entityId: 101,
        });
        await bankingManager.getBanking(false);
        expect(fetchSpy.mock.calls.length).toBeGreaterThan(fetchCallsBefore);

        fetchSpy.mockRestore();
    });
});

