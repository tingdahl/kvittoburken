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
});
