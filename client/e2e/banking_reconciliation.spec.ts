import path from 'node:path';
import { fileURLToPath } from 'node:url';
import {
    test,
    expect,
    openDesktopApp,
    createCompanyViaUI,
    navigateToPanel,
    bookManualTransactionViaUI,
    confirmModal,
    deleteActiveCompanyViaUI,
    uniqueName,
} from './helpers';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const HANDELSBANKEN_CSV_PATH = path.resolve(__dirname, '../test_data/bank_statements/handelsbanken_transaktioner.csv');

test.describe('Bank Account, Statement Import & Reconciliation', () => {
    test('creates bank account, imports bank statement, and reconciles 1:1, many-to-one, and one-to-many', async ({ page }, testInfo) => {
        test.setTimeout(120_000);
        await openDesktopApp(page);
        const companyName = uniqueName('BankCo', testInfo);
        await createCompanyViaUI(page, companyName);

        // 1. Create bank account linked to 1930
        await navigateToPanel(page, 'bank-accounts-panel');
        await page.locator('#add-bank-account-button').click();
        await expect(page.locator('#bank-account-modal')).toBeVisible();

        await page.locator('#bank-account-modal-bank-input').fill('Handelsbanken');
        await page.locator('#bank-account-modal-name-input').fill('Affärskonto');
        await page.locator('#bank-account-modal-number-input').fill('123456789');
        await page.locator('#bank-account-modal-iban-input').fill('SE0060000000000123456789');
        await page.locator('#bank-account-modal-bic-input').fill('HANDSESS');
        await page.locator('#bank-account-modal-accounting-select').selectOption('1930');
        await page.locator('#bank-account-modal-save-button').click();
        await expect(page.locator('#bank-account-modal')).toBeHidden({ timeout: 10_000 });

        const bankTableBody = page.locator('#bank-accounts-table-body');
        await expect(bankTableBody).toContainText('Affärskonto');
        await expect(bankTableBody).toContainText('1930');

        // 2. Import Handelsbanken CSV statement from Inbox (14 transactions)
        await navigateToPanel(page, 'inbox-panel');
        await page.locator('#inbox-bank-statement-input').setInputFiles(HANDELSBANKEN_CSV_PATH);

        const bankRows = page.locator('#inbox-bank-container table.inbox-bank-table tbody tr');
        await expect(bankRows).toHaveCount(14, { timeout: 15_000 });
        await expect(page.locator('#inbox-bank-container')).toContainText('Kontorsmaterial City');
        await expect(page.locator('#inbox-bank-container')).toContainText('Bokföringssystem AB');
        await expect(page.locator('#inbox-bank-container')).toContainText('Teleoperatören Sverige');
        await expect(page.locator('#inbox-bank-container')).toContainText('Pension & Spar AB');

        // 3. 1:1 reconciliation (1 bank event <-> 1 GL transaction) via Inbox -> Book
        const kontorsRow = bankRows.filter({ hasText: 'Kontorsmaterial City' });
        await kontorsRow.locator('.btn-book-bank-tx').click();
        await expect(page.locator('#add-transaction-panel')).toBeVisible({ timeout: 15_000 });
        await expect(page.locator('#pw-supplier-input')).toHaveValue('Kontorsmaterial City');
        await expect(page.locator('#pw-bank-tx-gallery')).toContainText('Kontorsmaterial City');

        const saveBtn = page.locator('#tx-save-button');
        await expect(saveBtn).toBeEnabled({ timeout: 10_000 });
        await saveBtn.click();
        await expect(page.locator('#transactions-panel')).toBeVisible({ timeout: 15_000 });

        const kontorsTxRow = page.locator('#transactions-table tr.transaction-row').filter({ hasText: 'Kontorsmaterial City' });
        await expect(kontorsTxRow).toBeVisible({ timeout: 10_000 });
        await expect(kontorsTxRow).toContainText('💳 1');
        await kontorsTxRow.click();
        await expect(
            page.locator('#transactions-table tr.transaction-detail-row .attached-bank-tx-table')
        ).toContainText('Kontorsmaterial City', { timeout: 10_000 });

        await navigateToPanel(page, 'inbox-panel');
        await expect(bankRows).toHaveCount(13, { timeout: 10_000 });
        await expect(bankRows.filter({ hasText: 'Kontorsmaterial City' })).toHaveCount(0);

        // 4. Many-to-One reconciliation (2 bank events <-> 1 GL transaction) via Transactions -> Couple modal
        // Sum: Bokföringssystem AB (-1533,75) + Teleoperatören Sverige (-162,75) = -1696,50
        await bookManualTransactionViaUI(page, {
            date: '2026-08-03',
            description: 'IT och Tele (N:1)',
            debitAccount: '6540',
            creditAccount: '1930',
            amount: '1696,50',
        });

        const nTo1Row = page.locator('#transactions-table tr.transaction-row').filter({ hasText: 'IT och Tele (N:1)' });
        await expect(nTo1Row).toBeVisible({ timeout: 10_000 });
        await nTo1Row.click();
        await page.locator('#transactions-table tr.transaction-detail-row .btn-attach-bank-tx').click();

        const attachModal = page.locator('#attach-bank-transactions-modal');
        await expect(attachModal).toBeVisible({ timeout: 10_000 });
        const attachConfirmBtn = page.locator('#attach-bank-tx-modal-confirm');
        await expect(attachConfirmBtn).toBeDisabled();

        await attachModal.locator('tr', { hasText: 'Bokföringssystem AB' }).locator('.attach-modal-checkbox').check();
        await expect(attachConfirmBtn).toBeDisabled();

        await attachModal.locator('tr', { hasText: 'Teleoperatören Sverige' }).locator('.attach-modal-checkbox').check();
        await expect(attachConfirmBtn).toBeEnabled();
        await expect(page.locator('#attach-bank-tx-summary')).toContainText('✓');
        await attachConfirmBtn.click();
        await expect(attachModal).toBeHidden({ timeout: 10_000 });

        // CacheSync refreshes the transactions table after reconcile, collapsing the detail row
        await expect(nTo1Row).toContainText('💳 2', { timeout: 10_000 });
        await nTo1Row.click();

        const nTo1Detail = page.locator('#transactions-table tr.transaction-detail-row .transaction-bank-tx-section');
        await expect(nTo1Detail).toContainText('(2)', { timeout: 10_000 });
        await expect(nTo1Detail.locator('.attached-bank-tx-table')).toContainText('Bokföringssystem AB');
        await expect(nTo1Detail.locator('.attached-bank-tx-table')).toContainText('Teleoperatören Sverige');

        await navigateToPanel(page, 'inbox-panel');
        await expect(bankRows).toHaveCount(11, { timeout: 10_000 });
        await expect(bankRows.filter({ hasText: 'Bokföringssystem AB' })).toHaveCount(0);
        await expect(bankRows.filter({ hasText: 'Teleoperatören Sverige' })).toHaveCount(0);

        // 5. One-to-Many reconciliation (1 bank event <-> 2 GL transactions) via Inbox -> Match existing modal
        // Pension & Spar AB (-15 480,00) = 10 000 + 5 480
        await bookManualTransactionViaUI(page, {
            date: '2026-08-06',
            description: 'Pension del 1 (1:N)',
            debitAccount: '7410',
            creditAccount: '1930',
            amount: '10000',
        });
        await bookManualTransactionViaUI(page, {
            date: '2026-08-06',
            description: 'Pension del 2 (1:N)',
            debitAccount: '7410',
            creditAccount: '1930',
            amount: '5480',
        });

        await navigateToPanel(page, 'inbox-panel');
        const pensionRow = bankRows.filter({ hasText: 'Pension & Spar AB' });
        await expect(pensionRow).toBeVisible({ timeout: 10_000 });
        await pensionRow.locator('.btn-match-bank-tx').click();

        const matchModal = page.locator('#match-accounting-transactions-modal');
        await expect(matchModal).toBeVisible({ timeout: 10_000 });
        const matchConfirmBtn = page.locator('#match-acc-tx-modal-confirm');
        await expect(matchConfirmBtn).toBeDisabled();

        await matchModal.locator('tr', { hasText: 'Pension del 1 (1:N)' }).locator('.match-acc-modal-checkbox').check();
        await expect(matchConfirmBtn).toBeDisabled();

        await matchModal.locator('tr', { hasText: 'Pension del 2 (1:N)' }).locator('.match-acc-modal-checkbox').check();
        await expect(matchConfirmBtn).toBeEnabled();
        await expect(page.locator('#match-acc-tx-summary')).toContainText('✓');
        await matchConfirmBtn.click();
        await expect(matchModal).toBeHidden({ timeout: 10_000 });

        await expect(bankRows).toHaveCount(10, { timeout: 10_000 });
        await expect(bankRows.filter({ hasText: 'Pension & Spar AB' })).toHaveCount(0);

        // Verify both GL transactions reference Pension & Spar AB
        await navigateToPanel(page, 'transactions-panel');
        const p1Row = page.locator('#transactions-table tr.transaction-row').filter({ hasText: 'Pension del 1 (1:N)' });
        await expect(p1Row).toContainText('💳 1', { timeout: 10_000 });
        await p1Row.click();
        await expect(
            page.locator('#transactions-table tr.transaction-detail-row .attached-bank-tx-table')
        ).toContainText('Pension & Spar AB', { timeout: 10_000 });

        const p2Row = page.locator('#transactions-table tr.transaction-row').filter({ hasText: 'Pension del 2 (1:N)' });
        await expect(p2Row).toContainText('💳 1', { timeout: 10_000 });
        await p2Row.click();
        await expect(
            page.locator('#transactions-table tr.transaction-detail-row .attached-bank-tx-table')
        ).toContainText('Pension & Spar AB', { timeout: 10_000 });

        // 6. Reload persistence check across all three reconciliation setups
        await page.reload();
        await expect(page.locator('#loading-state')).toBeHidden({ timeout: 15_000 });
        await navigateToPanel(page, 'transactions-panel');
        await expect(page.locator('#transactions-table tr.transaction-row').filter({ hasText: 'Kontorsmaterial City' })).toContainText('💳 1');
        await expect(page.locator('#transactions-table tr.transaction-row').filter({ hasText: 'IT och Tele (N:1)' })).toContainText('💳 2');
        await expect(page.locator('#transactions-table tr.transaction-row').filter({ hasText: 'Pension del 1 (1:N)' })).toContainText('💳 1');
        await expect(page.locator('#transactions-table tr.transaction-row').filter({ hasText: 'Pension del 2 (1:N)' })).toContainText('💳 1');

        await navigateToPanel(page, 'inbox-panel');
        await expect(page.locator('#inbox-bank-container table.inbox-bank-table tbody tr')).toHaveCount(10, { timeout: 10_000 });

        // 7. Unlink 1:1, N:1 (whole group), and 1:N, confirming every bank event returns to Inbox
        // 7a. Unlink 1:1 (Kontorsmaterial City)
        await navigateToPanel(page, 'transactions-panel');
        const unlink1to1Row = page.locator('#transactions-table tr.transaction-row').filter({ hasText: 'Kontorsmaterial City' });
        await unlink1to1Row.click();
        await page.locator('#transactions-table tr.transaction-detail-row .bank-tx-detach-btn').first().click();
        await confirmModal(page);
        await expect(unlink1to1Row).not.toContainText('💳', { timeout: 10_000 });

        await navigateToPanel(page, 'inbox-panel');
        await expect(bankRows).toHaveCount(11, { timeout: 10_000 });
        await expect(bankRows.filter({ hasText: 'Kontorsmaterial City' })).toHaveCount(1);

        // 7b. Unlink N:1 (clicking one sibling detach button unlinks BOTH bank events)
        await navigateToPanel(page, 'transactions-panel');
        const unlinkNto1Row = page.locator('#transactions-table tr.transaction-row').filter({ hasText: 'IT och Tele (N:1)' });
        await unlinkNto1Row.click();
        await page.locator('#transactions-table tr.transaction-detail-row .bank-tx-detach-btn').first().click();
        await confirmModal(page);
        await expect(unlinkNto1Row).not.toContainText('💳', { timeout: 10_000 });

        await navigateToPanel(page, 'inbox-panel');
        await expect(bankRows).toHaveCount(13, { timeout: 10_000 });
        await expect(bankRows.filter({ hasText: 'Bokföringssystem AB' })).toHaveCount(1);
        await expect(bankRows.filter({ hasText: 'Teleoperatören Sverige' })).toHaveCount(1);

        // 7c. Unlink 1:N (unlinking from one GL tx clears the link from BOTH GL txs)
        await navigateToPanel(page, 'transactions-panel');
        const unlink1toNRow = page.locator('#transactions-table tr.transaction-row').filter({ hasText: 'Pension del 1 (1:N)' });
        await unlink1toNRow.click();
        await page.locator('#transactions-table tr.transaction-detail-row .bank-tx-detach-btn').first().click();
        await confirmModal(page);
        await expect(page.locator('#transactions-table tr.transaction-row').filter({ hasText: 'Pension del 1 (1:N)' })).not.toContainText('💳', { timeout: 10_000 });
        await expect(page.locator('#transactions-table tr.transaction-row').filter({ hasText: 'Pension del 2 (1:N)' })).not.toContainText('💳', { timeout: 10_000 });

        await navigateToPanel(page, 'inbox-panel');
        await expect(bankRows).toHaveCount(14, { timeout: 10_000 });
        await expect(bankRows.filter({ hasText: 'Pension & Spar AB' })).toHaveCount(1);

        // Verify unlinked state persists across reload
        await page.reload();
        await expect(page.locator('#loading-state')).toBeHidden({ timeout: 15_000 });
        await navigateToPanel(page, 'inbox-panel');
        await expect(page.locator('#inbox-bank-container table.inbox-bank-table tbody tr')).toHaveCount(14, { timeout: 10_000 });

        await deleteActiveCompanyViaUI(page);
    });
});
