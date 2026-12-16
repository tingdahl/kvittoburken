import {
    test,
    expect,
    openDesktopApp,
    createCompanyViaUI,
    navigateToPanel,
    deleteActiveCompanyViaUI,
    uniqueName,
} from './helpers';

test.describe('Company Lifecycle & Desktop Restrictions', () => {
    test('creates, updates settings, switches companies, hides multi-user panel, and deletes company', async ({ page }, testInfo) => {
        await openDesktopApp(page);

        const companyA = uniqueName('CompanyA', testInfo);
        const companyB = uniqueName('CompanyB', testInfo);

        await createCompanyViaUI(page, companyA);
        await expect(page.locator('#current-role')).not.toHaveText('');

        // Verify Company Settings persistence and desktop single-user gating
        await navigateToPanel(page, 'company-settings-panel');
        await expect(page.locator('#company-users-section')).toBeHidden();

        await page.locator('#legal-id-input').fill('556123-4567');
        await page.locator('#vat-number-input').fill('SE556123456701');
        // Select Aktiebolag ("1") then verify save & persistence across reload
        await page.locator('#company-type-select').selectOption('1');
        await page.locator('#save-company-button').click();
        await expect(page.locator('#company-settings-panel .status-success, #company-settings-status')).toBeVisible({ timeout: 10_000 }).catch(() => {});

        await page.reload();
        await expect(page.locator('#loading-state')).toBeHidden({ timeout: 15_000 });
        await navigateToPanel(page, 'company-settings-panel');
        await expect(page.locator('#legal-id-input')).toHaveValue('556123-4567');
        await expect(page.locator('#vat-number-input')).toHaveValue('SE556123456701');
        await expect(page.locator('#company-type-select')).toHaveValue('1');

        // Create second company and switch back to first via dropdown
        await createCompanyViaUI(page, companyB);
        await expect(page.locator('#company-name')).toContainText(companyB);

        await navigateToPanel(page, 'select-company-panel');
        const dropdown = page.locator('#company-select-dropdown');
        await expect(dropdown).toContainText(companyA);
        await expect(dropdown).toContainText(companyB);

        const companyAValue = await dropdown
            .locator('option', { hasText: companyA })
            .first()
            .getAttribute('value');
        expect(companyAValue).toBeTruthy();
        await dropdown.selectOption(companyAValue!);
        await page.locator('#load-company-button').click();
        await expect(page.locator('#company-name')).toContainText(companyA);

        // Delete Company A cleanly (soft-deleted entries are marked with data-deleted="true")
        await deleteActiveCompanyViaUI(page);
        const deletedOpt = page.locator('#company-select-dropdown option[data-deleted="true"]', { hasText: companyA });
        await expect(deletedOpt).toHaveCount(1);

        // Also select and delete Company B so database stays clean
        const companyBValue = await page
            .locator('#company-select-dropdown option:not([data-deleted="true"])', { hasText: companyB })
            .first()
            .getAttribute('value');
        if (companyBValue) {
            await page.locator('#company-select-dropdown').selectOption(companyBValue);
            await page.locator('#load-company-button').click();
            await expect(page.locator('#company-name')).toContainText(companyB);
            await deleteActiveCompanyViaUI(page);
        }
    });
});
