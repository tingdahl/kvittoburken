import { BankingManager } from "./banking_manager.js";
import { banking } from "../../proto/compiled_proto.js";
import { I18n } from "../../core/i18n.js";
import { CLASS_HIDDEN, CLASS_SELECTED } from "../../core/common.js";
import { dateStringFromDateNumber, getCurrencyString, escapeHtml } from "../../core/utils.js";

export interface AttachBankAccountTarget {
    bankAccount: banking.IBankAccountProto;
    targetAmount: number; // in cents / ören (positive for debit/deposit, negative for credit/withdrawal)
}

export interface AttachedBankTxItem {
    accountId: number;
    accountName: string;
    bankName: string;
    transaction: banking.IBankTransactionProto;
}

export interface AttachBankTransactionsModalOptions {
    bankingManager: BankingManager;
    targets: AttachBankAccountTarget[];
    existingSelected: AttachedBankTxItem[];
    onConfirm: (selectedItems: AttachedBankTxItem[]) => Promise<void> | void;
}

interface AvailableTxEntry {
    accountId: number;
    accountName: string;
    bankName: string;
    accountingAccountNumber?: number | null;
    accountDisplay: string;
    transaction: banking.IBankTransactionProto;
    key: string;
}

/**
 * Displays a popup modal for attaching bank transactions to an accounting transaction.
 * Supports multiple bank accounts on the same transaction (e.g. internal transfers)
 * and enforces that the sum of selected transactions for each bank account matches its GL target amount.
 */
export async function showAttachBankTransactionsModal(options: AttachBankTransactionsModalOptions): Promise<void> {
    const modal = document.getElementById('attach-bank-transactions-modal');
    const modalTitle = document.getElementById('attach-bank-tx-modal-title');
    const modalBody = document.getElementById('attach-bank-tx-modal-body');
    const modalSummary = document.getElementById('attach-bank-tx-summary');
    const closeBtn = document.getElementById('attach-bank-tx-modal-close') as HTMLButtonElement | null;
    const cancelBtn = document.getElementById('attach-bank-tx-modal-cancel') as HTMLButtonElement | null;
    const confirmBtn = document.getElementById('attach-bank-tx-modal-confirm') as HTMLButtonElement | null;

    if (!modal || !modalBody || !modalSummary || !confirmBtn) {
        console.error("[AttachModal] Could not find required DOM elements for attach-bank-transactions-modal:", {
            modal,
            modalBody,
            modalSummary,
            confirmBtn,
        });
        return;
    }

    if (modalTitle) {
        modalTitle.textContent = I18n.t('COUPLE_BANK_TRANSACTIONS') || 'Koppla bankhändelser';
    }

    modalBody.innerHTML = `
        <div class="inbox-loading-state">
            <div class="spinner"></div>
            <p>${I18n.t('INITIALIZING') || 'Laddar...'}</p>
        </div>
    `;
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
        const fetchedAccounts = await options.bankingManager.getAccounts();
        const existingSelectedKeys = new Set(
            options.existingSelected
                .filter(item => item.transaction.transactionId != null)
                .map(item => `${item.accountId}_${item.transaction.transactionId}`)
        );

        const availableEntries: AvailableTxEntry[] = [];
        const targetMap = new Map<number, AttachBankAccountTarget>();

        for (const target of options.targets) {
            const acc = target.bankAccount;
            const liveAcc = fetchedAccounts.find(a =>
                (acc.accountingAccountNumber && a.accountingAccountNumber === acc.accountingAccountNumber) ||
                ((a.accountId ?? 0) === (acc.accountId ?? 0))
            ) || acc;

            const accId = liveAcc.accountId ?? 0;
            targetMap.set(accId, {
                bankAccount: liveAcc,
                targetAmount: target.targetAmount,
            });

            const accountDisplay = `${liveAcc.accountingAccountNumber ? `${liveAcc.accountingAccountNumber} - ` : ''}${liveAcc.bankName || ''} ${liveAcc.accountName ? `(${liveAcc.accountName})` : ''}`.trim();
            const txs = liveAcc.transactions || [];

            for (const tx of txs) {
                if (tx.transactionId == null) continue;
                const key = `${accId}_${tx.transactionId}`;
                const isSelected = existingSelectedKeys.has(key);
                const isUnassociated = !tx.transactionIds || tx.transactionIds.length === 0;

                if (isSelected || isUnassociated) {
                    availableEntries.push({
                        accountId: accId,
                        accountName: liveAcc.accountName || '',
                        bankName: liveAcc.bankName || '',
                        accountingAccountNumber: liveAcc.accountingAccountNumber,
                        accountDisplay,
                        transaction: tx,
                        key,
                    });
                }
            }
        }

        // Sort descending by date
        availableEntries.sort((a, b) => {
            const dateA = a.transaction.dateId || a.transaction.valueDateId || 0;
            const dateB = b.transaction.dateId || b.transaction.valueDateId || 0;
            return dateB - dateA;
        });

        if (availableEntries.length === 0) {
            modalBody.innerHTML = `
                <div class="inbox-empty-modal">
                    <span class="inbox-empty-icon">💳</span>
                    <h3>${I18n.t('NO_UNASSOCIATED_TRANSACTIONS') || 'Inga okopplade händelser'}</h3>
                    <p>${I18n.t('NO_UNASSOCIATED_BANK_TX_FOR_ACCOUNT') || 'Det finns inga okopplade bankhändelser för dessa konton.'}</p>
                </div>
            `;
            confirmBtn.disabled = true;
            return;
        }

        const selectedKeys = new Set<string>(existingSelectedKeys);
        const multiAccount = options.targets.length > 1;

        const renderTableAndSummary = () => {
            const rowsHtml = availableEntries.map(entry => {
                const isSelected = selectedKeys.has(entry.key);
                const tx = entry.transaction;
                const dateStr = tx.dateId ? dateStringFromDateNumber(tx.dateId) : (tx.valueDateId ? dateStringFromDateNumber(tx.valueDateId) : '-');
                const rawAmount = Number(tx.amount || 0);
                const amountFormatted = getCurrencyString(rawAmount);
                const amountClass = rawAmount >= 0 ? 'text-success font-semibold' : 'text-danger font-semibold';
                const signPrefix = rawAmount > 0 ? '+' : '';

                const accountDisplay = escapeHtml(entry.accountDisplay);
                const safeTxText = escapeHtml(tx.text || '-');
                const safeSwishSender = escapeHtml(tx.swishSender || '');
                const safeBankTxId = escapeHtml(tx.bankTransactionId || '');

                return `
                    <tr data-entry-key="${entry.key}" class="${isSelected ? 'selected' : ''}">
                        <td class="col-checkbox">
                            <input type="checkbox" class="attach-modal-checkbox" data-entry-key="${entry.key}" ${isSelected ? 'checked' : ''} />
                        </td>
                        <td><span class="table-cell-date">${dateStr}</span></td>
                        ${multiAccount ? `<td><span class="text-secondary font-medium">${accountDisplay}</span></td>` : ''}
                        <td>
                            <div>${safeTxText}</div>
                            ${safeSwishSender ? `<div class="text-muted text-xs">Swish: ${safeSwishSender}</div>` : ''}
                            ${safeBankTxId ? `<div class="text-muted text-xs">Ref: ${safeBankTxId}</div>` : ''}
                        </td>
                        <td class="text-right ${amountClass}">
                            ${signPrefix}${amountFormatted}
                        </td>
                    </tr>
                `;
            }).join('');

            const targetsBannerHtml = options.targets.map(target => {
                const acc = target.bankAccount;
                const accDisplay = escapeHtml(`${acc.accountingAccountNumber ? `${acc.accountingAccountNumber} - ` : ''}${acc.bankName || acc.accountName || 'Bankkonto'}`);
                return `
                    <div class="target-amount-item">
                        <span>${accDisplay}:</span>
                        <strong>${getCurrencyString(target.targetAmount)}</strong>
                    </div>
                `;
            }).join('');

            modalBody.innerHTML = `
                <div class="attach-modal-header-banner">
                    <div class="target-amounts-group">
                        <span class="target-header-label">${I18n.t('AMOUNT_IN_TRANSACTION') || 'Belopp i verifikationen:'}</span>
                        ${targetsBannerHtml}
                    </div>
                    <div class="text-muted text-xs">
                        ${I18n.t('MATCHING_CONDITION_DESC') || 'Välj bankhändelser vars summa exakt motsvarar beloppet per bankkonto.'}
                    </div>
                </div>

                <div class="table-responsive attach-modal-table-container">
                    <table class="table inbox-bank-table attach-bank-table">
                        <thead>
                            <tr>
                                <th class="col-checkbox"></th>
                                <th>${I18n.t('DATE') || 'Datum'}</th>
                                ${multiAccount ? `<th>${I18n.t('BANK_ACCOUNT') || 'Bankkonto'}</th>` : ''}
                                <th>${I18n.t('TRANSACTION_TEXT') || 'Text'}</th>
                                <th class="text-right">${I18n.t('AMOUNT') || 'Belopp'}</th>
                            </tr>
                        </thead>
                        <tbody>
                            ${rowsHtml}
                        </tbody>
                    </table>
                </div>
            `;

            updateSummary();

            // Bind checkbox events
            const checkboxes = modalBody.querySelectorAll('.attach-modal-checkbox') as NodeListOf<HTMLInputElement>;
            checkboxes.forEach(cb => {
                cb.addEventListener('change', () => {
                    const key = cb.getAttribute('data-entry-key');
                    if (!key) return;
                    const row = cb.closest('tr');
                    if (cb.checked) {
                        selectedKeys.add(key);
                        row?.classList.add(CLASS_SELECTED);
                    } else {
                        selectedKeys.delete(key);
                        row?.classList.remove(CLASS_SELECTED);
                    }
                    updateSummary();
                });
            });
        };

        const updateSummary = () => {
            const selectedEntriesByAccount = new Map<number, AvailableTxEntry[]>();
            const selectedList: AttachedBankTxItem[] = [];

            for (const entry of availableEntries) {
                if (selectedKeys.has(entry.key)) {
                    const list = selectedEntriesByAccount.get(entry.accountId) || [];
                    list.push(entry);
                    selectedEntriesByAccount.set(entry.accountId, list);

                    selectedList.push({
                        accountId: entry.accountId,
                        accountName: entry.accountName,
                        bankName: entry.bankName,
                        transaction: entry.transaction,
                    });
                }
            }

            let allTargetsMatched = options.targets.length > 0;
            const indicatorsHtml: string[] = [];

            for (const target of options.targets) {
                const accId = target.bankAccount.accountId ?? 0;
                const entries = selectedEntriesByAccount.get(accId) || [];
                let sum = 0;
                for (const e of entries) {
                    sum += Number(e.transaction.amount || 0);
                }

                const isTargetMatched = (target.targetAmount === 0 && sum === 0) || (entries.length > 0 && sum === target.targetAmount);
                if (!isTargetMatched) {
                    allTargetsMatched = false;
                }

                const diff = target.targetAmount - sum;
                const accLabel = target.bankAccount.accountingAccountNumber ? `${target.bankAccount.accountingAccountNumber}` : (target.bankAccount.bankName || 'Bank');

                indicatorsHtml.push(`
                    <div class="sum-indicator-item">
                        <span>${accLabel}: <strong>${getCurrencyString(sum)}</strong></span>
                        ${isTargetMatched ? `
                            <span class="badge-success">✓ ${I18n.t('AMOUNTS_MATCH') || 'Matchar!'}</span>
                        ` : `
                            <span class="badge-warning">${I18n.t('DIFF') || 'Diff'}: ${getCurrencyString(diff)}</span>
                        `}
                    </div>
                `);
            }

            modalSummary.innerHTML = `
                <div class="modal-sum-indicators">
                    ${indicatorsHtml.join('')}
                </div>
            `;

            confirmBtn.disabled = !allTargetsMatched || selectedList.length === 0;

            confirmBtn.onclick = async () => {
                if (!allTargetsMatched || selectedList.length === 0) return;
                confirmBtn.disabled = true;
                try {
                    await options.onConfirm(selectedList);
                    closeModal();
                } catch (err: any) {
                    console.error("Failed to confirm attached bank transactions:", err);
                    alert(err?.message || I18n.t('ERROR_SAVE_FAILED'));
                    confirmBtn.disabled = false;
                }
            };
        };

        renderTableAndSummary();

    } catch (err: any) {
        console.error("Failed to load bank transactions in attach modal:", err);
        modalBody.innerHTML = `
            <div class="inbox-error-message">
                <p class="text-danger">${escapeHtml(err?.message) || I18n.t('FAILED_TO_CONNECT')}</p>
            </div>
        `;
        confirmBtn.disabled = true;
    }
}
