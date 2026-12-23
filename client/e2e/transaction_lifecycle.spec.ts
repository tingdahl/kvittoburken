import path from 'node:path';
import { fileURLToPath } from 'node:url';
import {
    test,
    expect,
    openDesktopApp,
    createCompanyViaUI,
    navigateToPanel,
    confirmModal,
    deleteActiveCompanyViaUI,
    uniqueName,
} from './helpers';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const RECEIPT_PDF_PATH = path.resolve(__dirname, '../test_data/receipts/document.pdf');
const HANDELSBANKEN_CSV_PATH = path.resolve(__dirname, '../test_data/bank_statements/handelsbanken_transaktioner.csv');

test.describe('Transaction Replacement, Attachment Transfer & Deletion', () => {
    test('replaces edited transaction transferring receipt and bank link, detaches/reattaches receipt, and unlinks both on delete', async ({ page }, testInfo) => {
        test.setTimeout(120_000);
        await openDesktopApp(page);
        const companyName = uniqueName('ReplaceCo', testInfo);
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

        // 2. Upload receipt PDF and import Handelsbanken CSV statement (14 bank events)
        await navigateToPanel(page, 'inbox-panel');
        await page.locator('#inbox-file-input').setInputFiles(RECEIPT_PDF_PATH);
        await expect(
            page.locator('#inbox-gallery-container .unassigned-card').filter({ hasText: 'document.pdf' })
        ).toBeVisible({ timeout: 15_000 });

        await page.locator('#inbox-bank-statement-input').setInputFiles(HANDELSBANKEN_CSV_PATH);
        const bankRows = page.locator('#inbox-bank-container table.inbox-bank-table tbody tr');
        await expect(bankRows).toHaveCount(14, { timeout: 15_000 });

        // 3. Book Kontorsmaterial City (2026-1) linked to BOTH the bank event and the receipt PDF
        await bankRows.filter({ hasText: 'Kontorsmaterial City' }).locator('.btn-book-bank-tx').click();
        await expect(page.locator('#add-transaction-panel')).toBeVisible({ timeout: 15_000 });
        await expect(page.locator('#pw-bank-tx-gallery')).toContainText('Kontorsmaterial City');

        await page.locator('#pw-attach-unassigned-btn').click();
        const filesModal = page.locator('#unassigned-files-modal');
        await expect(filesModal).toBeVisible({ timeout: 10_000 });
        await filesModal.locator('.unassigned-modal-card', { hasText: 'document.pdf' }).locator('.attach-file-btn').click();
        await expect(filesModal).toBeHidden({ timeout: 10_000 });
        await expect(page.locator('#pw-attachments-gallery')).toContainText('document.pdf');

        const saveBtn = page.locator('#tx-save-button');
        await expect(saveBtn).toBeEnabled({ timeout: 10_000 });
        await saveBtn.click();
        await expect(page.locator('#transactions-panel')).toBeVisible({ timeout: 15_000 });

        const origRow = page.locator('#transactions-table tr.transaction-row').filter({ hasText: 'Kontorsmaterial City' });
        await expect(origRow).toBeVisible({ timeout: 10_000 });
        await expect(origRow).toContainText('2026-1');
        await expect(origRow).toContainText('📎 1');
        await expect(origRow).toContainText('💳 1');

        // 4. Financial edit (5410 -> 6110) with SAME bank amount creates cancellation (2026-2) + replacement (2026-3)
        // and transfers both receipt attachment and bank reconciliation link to 2026-3
        await origRow.click();
        await page.locator('#transactions-table tr.transaction-detail-row .tx-edit-btn').click();
        await expect(page.locator('#tx-editor-desc')).toBeVisible({ timeout: 10_000 });

        const updatedDesc = 'Kontorsmaterial City (rättad)';
        await page.locator('#tx-editor-desc').fill(updatedDesc);

        // Locate the expense mutation row containing 5410 dynamically (avoid assuming row index order)
        const mutationRows = page.locator('#tx-editor-mutations-body tr.mutation-row');
        const rowCount = await mutationRows.count();
        let changed = false;
        for (let i = 0; i < rowCount; i++) {
            const input = mutationRows.nth(i).locator('.combobox-input');
            const val = await input.inputValue();
            if (val.includes('5410')) {
                await input.click();
                await input.fill('6110');
                const option = mutationRows.nth(i).locator('.combobox-option').filter({ hasText: '6110' }).first();
                await expect(option).toBeVisible({ timeout: 5_000 });
                await option.click();
                changed = true;
                break;
            }
        }
        expect(changed).toBe(true);

        const editorSaveBtn = page.locator('#tx-editor-save-btn');
        await expect(editorSaveBtn).toBeEnabled({ timeout: 10_000 });
        await editorSaveBtn.click();
        await confirmModal(page);

        const replacedRow = page.locator('#transactions-table tr.transaction-row').filter({ hasText: updatedDesc });
        await expect(replacedRow).toBeVisible({ timeout: 15_000 });
        await expect(replacedRow.locator('.table-cell-id')).toContainText('2026-3');
        await expect(replacedRow).toContainText('📎 1');
        await expect(replacedRow).toContainText('💳 1');

        await replacedRow.click();
        const detailRow = page.locator('#transactions-table tr.transaction-detail-row');
        await expect(detailRow.locator('.transaction-attachments-section .attachment-card')).toContainText('document.pdf', { timeout: 10_000 });
        await expect(detailRow.locator('.attached-bank-tx-table')).toContainText('Kontorsmaterial City', { timeout: 10_000 });

        // Toggle "Visa makulerade" ON and confirm cancelled original (2026-1) and cancellation (2026-2) are visible
        const deletedToggleLabel = page.locator('label[for="show-deleted-transactions-toggle"]');
        await deletedToggleLabel.click();
        await expect(page.locator('#transactions-table tr.transaction-row.cancelled').filter({ hasText: '2026-1' })).toBeVisible({ timeout: 10_000 });
        await expect(page.locator('#transactions-table tr.transaction-row.cancelled').filter({ hasText: '2026-2' })).toBeVisible({ timeout: 10_000 });
        await deletedToggleLabel.click();

        // 5. Verify replacement links persist across reload and neither item returned to Inbox
        await page.reload();
        await expect(page.locator('#loading-state')).toBeHidden({ timeout: 15_000 });
        await navigateToPanel(page, 'transactions-panel');
        const reloadedRow = page.locator('#transactions-table tr.transaction-row').filter({ hasText: updatedDesc });
        await expect(reloadedRow).toBeVisible({ timeout: 10_000 });
        await expect(reloadedRow.locator('.table-cell-id')).toContainText('2026-3');
        await expect(reloadedRow).toContainText('📎 1');
        await expect(reloadedRow).toContainText('💳 1');

        await navigateToPanel(page, 'inbox-panel');
        await expect(page.locator('#inbox-gallery-container .unassigned-card').filter({ hasText: 'document.pdf' })).toHaveCount(0);
        await expect(bankRows).toHaveCount(13, { timeout: 10_000 });
        await expect(bankRows.filter({ hasText: 'Kontorsmaterial City' })).toHaveCount(0);

        // 6. Detach receipt back to Inbox, then re-attach it from Inbox
        await navigateToPanel(page, 'transactions-panel');
        const rowForDetach = page.locator('#transactions-table tr.transaction-row').filter({ hasText: updatedDesc });
        await rowForDetach.click();
        await page.locator('#transactions-table tr.transaction-detail-row .attachment-detach-btn').click();
        await confirmModal(page);
        await expect(rowForDetach).not.toContainText('📎', { timeout: 10_000 });

        await navigateToPanel(page, 'inbox-panel');
        await expect(
            page.locator('#inbox-gallery-container .unassigned-card').filter({ hasText: 'document.pdf' })
        ).toBeVisible({ timeout: 10_000 });

        await navigateToPanel(page, 'transactions-panel');
        const rowForReattach = page.locator('#transactions-table tr.transaction-row').filter({ hasText: updatedDesc });
        await rowForReattach.click();
        await page.locator('#transactions-table tr.transaction-detail-row .attach-unassigned-btn').click();
        await expect(filesModal).toBeVisible({ timeout: 10_000 });
        await filesModal.locator('.unassigned-modal-card', { hasText: 'document.pdf' }).locator('.attach-file-btn').click();
        await expect(filesModal).toBeHidden({ timeout: 10_000 });
        // CacheSync refreshes the transactions table after setFileReference, collapsing the detail row
        await expect(rowForReattach).toContainText('📎 1', { timeout: 10_000 });
        await rowForReattach.click();
        await expect(page.locator('#transactions-table tr.transaction-detail-row .attachment-card')).toContainText('document.pdf', { timeout: 10_000 });

        // 7. Delete the replacement transaction -> verify BOTH receipt and bank event return to Inbox
        await page.locator('#transactions-table tr.transaction-detail-row .tx-delete-btn').click();
        await confirmModal(page);
        await expect(page.locator('#transactions-table tr.transaction-row').filter({ hasText: updatedDesc })).toHaveCount(0, { timeout: 10_000 });

        await navigateToPanel(page, 'inbox-panel');
        await expect(
            page.locator('#inbox-gallery-container .unassigned-card').filter({ hasText: 'document.pdf' })
        ).toBeVisible({ timeout: 10_000 });
        await expect(bankRows).toHaveCount(14, { timeout: 10_000 });
        await expect(bankRows.filter({ hasText: 'Kontorsmaterial City' })).toHaveCount(1);

        await deleteActiveCompanyViaUI(page);
    });
});
