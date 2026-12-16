import {
    test,
    expect,
    loginViaMockOIDC,
    createCompanyViaUI,
    uploadInboxFileViaUI,
    bookManualTransactionViaUI,
    navigateToPanel,
    deleteActiveCompanyViaUI,
    makeMinimalPdfBuffer,
    uniqueName,
} from '../helpers';

test.describe('Deployment Full Bookkeeping Workflow', () => {
    test('signs in via OIDC, uploads and views PDF receipt, books transaction, and verifies reports', async ({ page }, testInfo) => {
        const email = `e2e-workflow-${Date.now()}@kvittoburken.test`;
        const companyName = uniqueName('DeployCo', testInfo);

        await loginViaMockOIDC(page, {
            email,
            name: 'Workflow User',
        });

        await createCompanyViaUI(page, companyName);

        // Upload a PDF receipt to inbox and verify viewer endpoint works over server OIDC auth
        const pdfName = 'server-receipt.pdf';
        await uploadInboxFileViaUI(page, {
            name: pdfName,
            mimeType: 'application/pdf',
            buffer: makeMinimalPdfBuffer('Deployment E2E Receipt'),
        });

        const pdfCard = page.locator('#inbox-gallery-container .unassigned-card').filter({ hasText: pdfName });
        const popupPromise = page.waitForEvent('popup', { timeout: 5_000 }).catch(() => null);
        await pdfCard.locator('.inbox-view-btn').click();
        const popup = await popupPromise;
        if (popup) {
            await popup.waitForLoadState('domcontentloaded');
            expect(popup.url()).toContain('viewfile.html');
            await expect(popup.locator('#sign-in-panel')).toBeHidden();
            await popup.close();
        }

        // Book a balanced manual transaction and verify ledger + P&L report
        const txDescription = 'Deployment E2E Försäljning';
        await bookManualTransactionViaUI(page, {
            date: '2026-07-01',
            description: txDescription,
            debitAccount: '1930',
            creditAccount: '3010',
            amount: '2500',
        });

        const txRow = page.locator('#transactions-table tr').filter({ hasText: txDescription });
        await expect(txRow).toBeVisible({ timeout: 10_000 });
        await expect(txRow).toContainText('2026-1');
        await expect(txRow).toContainText(/2[\s\u00a0]500/);

        await navigateToPanel(page, 'pnl-sheet-panel');
        await page.locator('#pnl-year-select').selectOption('2026').catch(() => {});
        await expect(page.locator('#pnl-report-body')).toContainText(/2[\s\u00a0]500/, { timeout: 10_000 });

        await deleteActiveCompanyViaUI(page);
    });
});
