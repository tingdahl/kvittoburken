import { AccountingManager } from "../accounting/accounting_manager.js";
import { BankingManager } from "./banking_manager.js";
import { banking } from "../../proto/compiled_proto.js";
import { I18n } from "../../core/i18n.js";
import { CLASS_HIDDEN, CLASS_SELECTED } from "../../core/common.js";
import {
    dateStringFromDateNumber,
    formatTransactionId,
    getCurrencyString,
    escapeHtml,
} from "../../core/utils.js";

export interface MatchAccountingTransactionsModalOptions {
    accountingManager: AccountingManager;
    bankingManager: BankingManager;
    bankAccount: banking.IBankAccountProto;
    bankTransaction: banking.IBankTransactionProto;
    onConfirm: (selectedAccountingTxIds: number[]) => Promise<void> | void;
}

interface MatchableAccountingEntry {
    txId: number;
    dateId: number;
    description: string;
    amount: number; // in cents / ören on the linked bank accounting account
}

function toNumber(val: unknown): number {
    if (typeof val === 'number') return val;
    if (val && typeof (val as { toNumber?: () => number }).toNumber === 'function') {
        return (val as { toNumber: () => number }).toNumber();
    }
    return Number(val || 0);
}

/**
 * Displays a popup modal for matching 1 bank transaction to 1 or more existing GL transactions (1:1 or 1:N)
 * whose net amounts on the linked bank accounting account sum exactly to the bank transaction amount.
 */
export async function showMatchAccountingTransactionsModal(
    options: MatchAccountingTransactionsModalOptions
): Promise<void> {
    const modal = document.getElementById('match-accounting-transactions-modal');
    const modalTitle = document.getElementById('match-acc-tx-modal-title');
    const modalBody = document.getElementById('match-acc-tx-modal-body');
    const modalSummary = document.getElementById('match-acc-tx-summary');
    const closeBtn = document.getElementById('match-acc-tx-modal-close') as HTMLButtonElement | null;
    const cancelBtn = document.getElementById('match-acc-tx-modal-cancel') as HTMLButtonElement | null;
    const confirmBtn = document.getElementById('match-acc-tx-modal-confirm') as HTMLButtonElement | null;

    if (!modal || !modalBody || !modalSummary || !confirmBtn) {
        console.error("[MatchAccTxModal] Could not find required DOM elements for match-accounting-transactions-modal:", {
            modal,
            modalBody,
            modalSummary,
            confirmBtn,
        });
        return;
    }

    if (modalTitle) {
        modalTitle.textContent = I18n.t('MATCH_ACCOUNTING_TRANSACTIONS');
    }

    modalBody.innerHTML = `
        <div class="inbox-loading-state">
            <div class="spinner"></div>
            <p>${I18n.t('INITIALIZING')}</p>
        </div>
    `;
    modalSummary.innerHTML = '';
    confirmBtn.disabled = true;
    modal.classList.remove(CLASS_HIDDEN);
    modal.style.display = 'flex';

    const closeModal = () => {
        modal.classList.add(CLASS_HIDDEN);
        modal.style.display = 'none';
        modalBody.innerHTML = '';
        modalSummary.innerHTML = '';
        if (closeBtn) closeBtn.onclick = null;
        if (cancelBtn) cancelBtn.onclick = null;
        if (confirmBtn) confirmBtn.onclick = null;
        modal.onclick = null;
    };

    if (closeBtn) closeBtn.onclick = closeModal;
    if (cancelBtn) cancelBtn.onclick = closeModal;
    modal.onclick = (e) => {
        if (e.target === modal) closeModal();
    };

    try {
        const [fetchedAccounts, glTransactions] = await Promise.all([
            options.bankingManager.getAccounts(false),
            options.accountingManager.getTransactions(false),
        ]);

        const liveAcc = fetchedAccounts.find(a =>
            (a.accountId ?? 0) === (options.bankAccount.accountId ?? 0)
        ) || options.bankAccount;

        const accountingAccountNumber = liveAcc.accountingAccountNumber;
        if (!accountingAccountNumber || accountingAccountNumber <= 0) {
            modalBody.innerHTML = `
                <div class="inbox-empty-modal">
                    <span class="inbox-empty-icon">⚠️</span>
                    <h3>${I18n.t('ERROR_MISSING_ACCOUNTING_ACCOUNT')}</h3>
                </div>
            `;
            confirmBtn.disabled = true;
            return;
        }

        const cancelledIds = new Set<number>();
        for (const tx of glTransactions || []) {
            const cancelsId = tx.cancelsTransactionId ?? 0;
            if (cancelsId > 0) {
                cancelledIds.add(cancelsId);
                if (tx.transactionId != null) {
                    cancelledIds.add(Number(tx.transactionId));
                }
            }
        }

        const alreadyCoupledGlIds = new Set<number>();
        for (const bTx of liveAcc.transactions || []) {
            if (bTx.transactionId === options.bankTransaction.transactionId) {
                continue;
            }
            for (const glId of bTx.transactionIds || []) {
                alreadyCoupledGlIds.add(Number(glId));
            }
        }

        const entries: MatchableAccountingEntry[] = [];
        for (const tx of glTransactions || []) {
            if (tx.transactionId == null) continue;
            const txId = Number(tx.transactionId);
            if (cancelledIds.has(txId) || alreadyCoupledGlIds.has(txId)) continue;

            const rawVal = tx.columns?.[accountingAccountNumber];
            if (rawVal === undefined || rawVal === null) continue;
            const amount = toNumber(rawVal);
            if (amount === 0) continue;

            entries.push({
                txId,
                dateId: tx.dateId ?? 0,
                description: tx.description || '-',
                amount,
            });
        }

        entries.sort((a, b) => {
            const dateDiff = b.dateId - a.dateId;
            if (dateDiff !== 0) return dateDiff;
            return b.txId - a.txId;
        });

        if (entries.length === 0) {
            modalBody.innerHTML = `
                <div class="inbox-empty-modal">
                    <span class="inbox-empty-icon">📝</span>
                    <h3>${I18n.t('NO_MATCHABLE_ACCOUNTING_TX')}</h3>
                    <p>${I18n.t('NO_MATCHABLE_ACCOUNTING_TX_DESC')}</p>
                </div>
            `;
            confirmBtn.disabled = true;
            return;
        }

        const targetAmount = toNumber(options.bankTransaction.amount);
        const bankAccLabel = escapeHtml(
            `${accountingAccountNumber} - ${liveAcc.bankName || liveAcc.accountName || 'Bankkonto'}`
        );
        const bankTxText = escapeHtml(options.bankTransaction.text || '-');
        const selectedIds = new Set<number>();

        const rowsHtml = entries.map(entry => {
            const dateStr = entry.dateId ? dateStringFromDateNumber(entry.dateId) : '-';
            const amountFormatted = getCurrencyString(entry.amount);
            const amountClass = entry.amount >= 0 ? 'text-success font-semibold' : 'text-danger font-semibold';
            const signPrefix = entry.amount > 0 ? '+' : '';
            const safeDesc = escapeHtml(entry.description);

            return `
                <tr data-tx-id="${entry.txId}">
                    <td class="col-checkbox">
                        <input type="checkbox" class="match-acc-modal-checkbox" data-tx-id="${entry.txId}" />
                    </td>
                    <td><span class="table-cell-id">${formatTransactionId(entry.txId)}</span></td>
                    <td><span class="table-cell-date">${dateStr}</span></td>
                    <td>${safeDesc}</td>
                    <td class="text-right ${amountClass}">${signPrefix}${amountFormatted}</td>
                </tr>
            `;
        }).join('');

        modalBody.innerHTML = `
            <div class="attach-modal-header-banner">
                <div class="target-amounts-group">
                    <span class="target-header-label">${I18n.t('AMOUNT_IN_BANK_EVENT')}</span>
                    <div class="target-amount-item">
                        <span>${bankAccLabel} (${bankTxText}):</span>
                        <strong>${getCurrencyString(targetAmount)}</strong>
                    </div>
                </div>
                <div class="text-muted text-xs">
                    ${I18n.t('MATCH_ACCOUNTING_TX_DESC')}
                </div>
            </div>

            <div class="table-responsive attach-modal-table-container">
                <table class="table inbox-bank-table attach-bank-table">
                    <thead>
                        <tr>
                            <th class="col-checkbox"></th>
                            <th>${I18n.t('ID')}</th>
                            <th>${I18n.t('DATE')}</th>
                            <th>${I18n.t('TRANSACTION_DESCRIPTION')}</th>
                            <th class="text-right">${I18n.t('AMOUNT')}</th>
                        </tr>
                    </thead>
                    <tbody>
                        ${rowsHtml}
                    </tbody>
                </table>
            </div>
        `;

        const updateSummary = () => {
            let sum = 0;
            for (const entry of entries) {
                if (selectedIds.has(entry.txId)) {
                    sum += entry.amount;
                }
            }

            const isMatched = selectedIds.size > 0 && sum === targetAmount;
            const diff = targetAmount - sum;

            modalSummary.innerHTML = `
                <div class="modal-sum-indicators">
                    <div class="sum-indicator-item">
                        <span>${accountingAccountNumber}: <strong>${getCurrencyString(sum)}</strong></span>
                        ${isMatched ? `
                            <span class="badge-success">✓ ${I18n.t('AMOUNTS_MATCH')}</span>
                        ` : `
                            <span class="badge-warning">${I18n.t('DIFF')}: ${getCurrencyString(diff)}</span>
                        `}
                    </div>
                </div>
            `;

            confirmBtn.disabled = !isMatched;

            confirmBtn.onclick = async () => {
                if (!isMatched) return;
                confirmBtn.disabled = true;
                try {
                    await options.onConfirm(Array.from(selectedIds));
                    closeModal();
                } catch (err: any) {
                    console.error("Failed to confirm matched accounting transactions:", err);
                    alert(err?.message || I18n.t('ERROR_SAVE_FAILED'));
                    confirmBtn.disabled = false;
                }
            };
        };

        updateSummary();

        const checkboxes = modalBody.querySelectorAll('.match-acc-modal-checkbox') as NodeListOf<HTMLInputElement>;
        checkboxes.forEach(cb => {
            cb.addEventListener('change', () => {
                const idStr = cb.getAttribute('data-tx-id');
                if (!idStr) return;
                const txId = Number(idStr);
                const row = cb.closest('tr');
                if (cb.checked) {
                    selectedIds.add(txId);
                    row?.classList.add(CLASS_SELECTED);
                } else {
                    selectedIds.delete(txId);
                    row?.classList.remove(CLASS_SELECTED);
                }
                updateSummary();
            });
        });
    } catch (err: any) {
        console.error("Failed to load accounting transactions in match modal:", err);
        modalBody.innerHTML = `
            <div class="inbox-error-message">
                <p class="text-danger">${escapeHtml(err?.message) || I18n.t('FAILED_TO_CONNECT')}</p>
            </div>
        `;
        confirmBtn.disabled = true;
    }
}
