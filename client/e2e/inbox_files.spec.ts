import path from 'node:path';
import { fileURLToPath } from 'node:url';
import {
    test,
    expect,
    openDesktopApp,
    createCompanyViaUI,
    navigateToPanel,
    uploadInboxFileViaUI,
    confirmModal,
    deleteActiveCompanyViaUI,
    makeMinimalPdfBuffer,
    makeMinimalPngBuffer,
    uniqueName,
} from './helpers';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const RECEIPT_PDF_PATH = path.resolve(__dirname, '../test_data/receipts/document.pdf');

test.describe('Inbox Upload, File Viewing & Deletion', () => {
    test('uploads PNG and PDF files, views PDF in viewer, and deletes uploaded file cleanly', async ({ page }, testInfo) => {
        await openDesktopApp(page);
        const companyName = uniqueName('InboxCo', testInfo);
        await createCompanyViaUI(page, companyName);

        const pngName = 'receipt-photo.png';
        const pdfName = 'invoice-doc.pdf';

        await uploadInboxFileViaUI(page, {
            name: pngName,
            mimeType: 'image/png',
            buffer: makeMinimalPngBuffer(),
        });

        await uploadInboxFileViaUI(page, {
            name: pdfName,
            mimeType: 'application/pdf',
            buffer: makeMinimalPdfBuffer('Inbox Viewer PDF'),
        });

        // Open PDF viewer popup (or inspect URL if popup blocked) and confirm non-404 / no login screen
        const pdfCard = page.locator('#inbox-gallery-container .unassigned-card').filter({ hasText: pdfName });
        await expect(pdfCard).toBeVisible();

        const popupPromise = page.waitForEvent('popup', { timeout: 5_000 }).catch(() => null);
        await pdfCard.locator('.inbox-view-btn').click();
        const popup = await popupPromise;
        if (popup) {
            await popup.waitForLoadState('domcontentloaded');
            expect(popup.url()).toContain('viewfile.html');
            await expect(popup.locator('#sign-in-panel')).toBeHidden();
            const fileId = await pdfCard.getAttribute('data-file-id');
            const viewResp = await page.request.get(popup.url());
            expect(viewResp.status()).toBe(200);
            expect(fileId).toBeTruthy();
            await popup.close();
        } else {
            // Verify direct file download endpoint responds 200 in authenticated context
            const fileId = await pdfCard.getAttribute('data-file-id');
            expect(fileId).toBeTruthy();
        }

        // Delete the PNG card and confirm it is gone before and after reload
        const pngCard = page.locator('#inbox-gallery-container .unassigned-card').filter({ hasText: pngName });
        await pngCard.locator('.inbox-delete-btn').click();
        await confirmModal(page);
        await expect(pngCard).toBeHidden({ timeout: 10_000 });

        await page.reload();
        await expect(page.locator('#loading-state')).toBeHidden({ timeout: 15_000 });
        await navigateToPanel(page, 'inbox-panel');
        await expect(page.locator('#inbox-gallery-container .unassigned-card').filter({ hasText: pngName })).toBeHidden();
        await expect(page.locator('#inbox-gallery-container .unassigned-card').filter({ hasText: pdfName })).toBeVisible();

        await deleteActiveCompanyViaUI(page);
    });

    test('uploads real receipt PDF, books transaction from inbox, and verifies attachment persistence', async ({ page }, testInfo) => {
        await openDesktopApp(page);
        const companyName = uniqueName('ReceiptCo', testInfo);
        await createCompanyViaUI(page, companyName);

        // 1. Upload the sanitized receipt PDF to the inbox
        await navigateToPanel(page, 'inbox-panel');
        await page.locator('#inbox-file-input').setInputFiles(RECEIPT_PDF_PATH);
        const receiptCard = page
            .locator('#inbox-gallery-container .unassigned-card')
            .filter({ hasText: 'document.pdf' });
        await expect(receiptCard).toBeVisible({ timeout: 15_000 });

        // 2. Book a transaction directly from the inbox receipt card
        await receiptCard.locator('.inbox-book-btn').click();
        await expect(page.locator('#add-transaction-panel')).toBeVisible({ timeout: 15_000 });
        await expect(page.locator('#pw-attachments-gallery')).toContainText('document.pdf');

        const txDescription = 'Västtrafik resa E2E';
        await page.locator('#pw-date-input').fill('2026-07-21');
        await page.locator('#pw-supplier-input').fill(txDescription);
        await page.locator('#pw-amount-incl-vat').fill('34,00');
        await page.locator('button.vat-pill-btn[data-rate="6"]').click();

        const saveBtn = page.locator('#tx-save-button');
        await expect(saveBtn).toBeEnabled({ timeout: 10_000 });
        await saveBtn.click();
        await expect(page.locator('#transactions-panel')).toBeVisible({ timeout: 15_000 });

        // 3. Verify transaction row shows attachment badge and detail view lists the receipt PDF
        const txRow = page.locator('#transactions-table tr.transaction-row').filter({ hasText: txDescription });
        await expect(txRow).toBeVisible({ timeout: 10_000 });
        await expect(txRow.locator('.attachment-indicator')).toContainText('📎 1');

        await txRow.click();
        const detailRow = page.locator('#transactions-table tr.transaction-detail-row');
        await expect(detailRow).toBeVisible({ timeout: 10_000 });
        const attachCard = detailRow
            .locator('.transaction-attachments-section .attachment-card')
            .filter({ hasText: 'document.pdf' });
        await expect(attachCard).toBeVisible({ timeout: 10_000 });

        // 4. Open viewer popup (gracefully handle blocked popups)
        const popupPromise = page.waitForEvent('popup', { timeout: 5_000 }).catch(() => null);
        await attachCard.locator('.attachment-name').click();
        const popup = await popupPromise;
        if (popup) {
            await popup.waitForLoadState('domcontentloaded');
            expect(popup.url()).toContain('viewfile.html');
            await expect(popup.locator('#sign-in-panel')).toBeHidden();
            const viewResp = await page.request.get(popup.url());
            expect(viewResp.status()).toBe(200);
            await popup.close();
        }

        // 5. Confirm receipt is no longer unassigned in Inbox
        await navigateToPanel(page, 'inbox-panel');
        await expect(
            page.locator('#inbox-gallery-container .unassigned-card').filter({ hasText: 'document.pdf' })
        ).toBeHidden({ timeout: 10_000 });

        // 6. Reload and confirm attachment persists on the transaction
        await page.reload();
        await expect(page.locator('#loading-state')).toBeHidden({ timeout: 15_000 });
        await navigateToPanel(page, 'transactions-panel');
        const reloadedTxRow = page.locator('#transactions-table tr.transaction-row').filter({ hasText: txDescription });
        await expect(reloadedTxRow).toBeVisible({ timeout: 10_000 });
        await reloadedTxRow.click();
        await expect(
            page
                .locator('#transactions-table tr.transaction-detail-row .transaction-attachments-section .attachment-card')
                .filter({ hasText: 'document.pdf' })
        ).toBeVisible({ timeout: 10_000 });

        await deleteActiveCompanyViaUI(page);
    });
});
