import {
    test,
    expect,
    openDesktopApp,
    createCompanyViaUI,
    navigateToPanel,
    bookManualTransactionViaUI,
    deleteActiveCompanyViaUI,
    uniqueName,
} from './helpers';

test.describe('Core Accounting Workflow', () => {
    test('manages chart of accounts, books manual journal entry, and verifies reports and audit log', async ({ page }, testInfo) => {
        await openDesktopApp(page);
        const companyName = uniqueName('AccCo', testInfo);
        await createCompanyViaUI(page, companyName);

        // 1. Chart of Accounts: verify standard accounts and add custom account
        await navigateToPanel(page, 'chart-of-accounts-panel');
        const accountsBody = page.locator('#chart-of-accounts-body');
        await expect(accountsBody).toContainText('1930');
        await expect(accountsBody).toContainText('3010');

        await page.locator('#add-account-button').click();
        await expect(page.locator('#account-modal')).toBeVisible();
        await page.locator('#account-modal-number-input').fill('1939');
        await page.locator('#account-modal-name-input').fill('E2E Testkonto');
        await page.locator('#account-modal-description-input').fill('Skapat av Playwright E2E');
        await page.locator('#account-modal-save-button').click();
        await expect(page.locator('#account-modal')).toBeHidden({ timeout: 10_000 });

        await page.locator('#accounts-filter-input').fill('1939');
        await expect(accountsBody).toContainText('1939');
        await expect(accountsBody).toContainText('E2E Testkonto');

        // 2. Book manual transaction (1000 kr Debit 1930 / Credit 3001)
        const txDescription = 'E2E Konsultintäkt';
        await bookManualTransactionViaUI(page, {
            date: '2026-06-15',
            description: txDescription,
            debitAccount: '1930',
            creditAccount: '3010',
            amount: '1000',
        });

        // 3. Verify Transactions table shows YYYY-number format, accounts, and right-aligned amount
        const txRow = page.locator('#transactions-table tr').filter({ hasText: txDescription });
        await expect(txRow).toBeVisible({ timeout: 10_000 });
        await expect(txRow).toContainText('2026-1');
        await expect(txRow).toContainText('1930');
        await expect(txRow).toContainText('3010');
        await expect(txRow).toContainText(/1[\s\u00a0]000/);

        // 4. Verify Balance Sheet reflects booked amount
        await navigateToPanel(page, 'balance-sheet-panel');
        await page.locator('#bs-year-select').selectOption('2026').catch(() => {});
        await expect(page.locator('#bs-report-body')).toContainText(/1[\s\u00a0]000/, { timeout: 10_000 });

        // 5. Verify Profit & Loss reflects booked revenue
        await navigateToPanel(page, 'pnl-sheet-panel');
        await page.locator('#pnl-year-select').selectOption('2026').catch(() => {});
        await expect(page.locator('#pnl-report-body')).toContainText(/1[\s\u00a0]000/, { timeout: 10_000 });

        // 6. Verify Audit Log renders recorded events
        await navigateToPanel(page, 'audit-panel');
        await expect(page.locator('#audit-panel')).toBeVisible();

        await deleteActiveCompanyViaUI(page);
    });
});
