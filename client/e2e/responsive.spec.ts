import {
    test,
    expect,
    openDesktopApp,
    createCompanyViaUI,
    navigateToPanel,
    deleteActiveCompanyViaUI,
    assertNoHorizontalOverflow,
    uniqueName,
} from './helpers';

const PANELS_TO_AUDIT = [
    'company-summary-panel',
    'inbox-panel',
    'transactions-panel',
    'add-transaction-panel',
    'balance-sheet-panel',
    'pnl-sheet-panel',
    'chart-of-accounts-panel',
    'bank-accounts-panel',
    'company-settings-panel',
    'accounting-settings-panel',
    'audit-panel',
    'select-company-panel',
];

test.describe('Responsive Layout & Navigation', () => {
    test('renders all panels without horizontal overflow and supports mobile navigation', async ({ page }, testInfo) => {
        await openDesktopApp(page);
        const companyName = uniqueName('RespCo', testInfo);
        await createCompanyViaUI(page, companyName);

        const viewport = page.viewportSize();
        const isMobile = (viewport?.width ?? 1280) < 768;

        if (isMobile) {
            const toggle = page.locator('#mobile-menu-toggle');
            const sidebar = page.locator('#sidebar-container');
            await expect(toggle).toBeVisible();

            await toggle.click();
            await expect(sidebar).toHaveClass(/\bopen\b/);

            // Escape key closes mobile drawer
            await page.keyboard.press('Escape');
            await expect(sidebar).not.toHaveClass(/\bopen\b/);

            // Close button also closes mobile drawer
            await toggle.click();
            await expect(sidebar).toHaveClass(/\bopen\b/);
            await page.locator('#mobile-menu-close').click();
            await expect(sidebar).not.toHaveClass(/\bopen\b/);
        }

        for (const panelId of PANELS_TO_AUDIT) {
            await navigateToPanel(page, panelId);
            await assertNoHorizontalOverflow(page, {
                ignoreSelectors: ['#sidebar-container:not(.open)'],
            });
        }

        await deleteActiveCompanyViaUI(page);
    });
});
