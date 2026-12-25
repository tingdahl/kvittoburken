import {
    test,
    expect,
    loginViaMockOIDC,
    createCompanyViaUI,
    navigateToPanel,
    deleteActiveCompanyViaUI,
    waitForAppReady,
    waitForServerLogLine,
    uniqueName,
} from '../helpers';

test.describe('OIDC Authentication & Multi-User Invitations', () => {
    test('authenticates via Mock OIDC, persists session, and completes invitation acceptance', async ({ page, browser }, testInfo) => {
        test.setTimeout(90_000);
        const suffix = `${Date.now()}-${Math.random().toString(36).slice(2, 6)}`;
        const adminEmail = `e2e-admin-${suffix}@kvittoburken.test`;
        const inviteeEmail = `e2e-bookkeeper-${suffix}@kvittoburken.test`;
        const companyName = uniqueName('InviteCo', testInfo);

        // 1. User A signs in via OIDC and creates a company
        await loginViaMockOIDC(page, {
            email: adminEmail,
            name: 'E2E Admin',
        });

        await expect(page.locator('#user')).toContainText(adminEmail);
        await page.reload();
        await waitForAppReady(page);
        await expect(page.locator('#sign-in-panel')).toBeHidden();
        await expect(page.locator('#user')).toContainText(adminEmail);

        await createCompanyViaUI(page, companyName);

        // 2. User A opens Company Settings and invites User B as Bokförare (Role 1)
        await navigateToPanel(page, 'company-settings-panel');
        await expect(page.locator('#company-users-section')).toBeVisible();

        await page.locator('#new-user-email-input').fill(inviteeEmail);
        await page.locator('#new-user-role-input').selectOption('1');
        await page.locator('#add-user-button').click();

        const inviteBanner = page.locator('#invite-result-banner');
        await expect(inviteBanner).toBeVisible({ timeout: 10_000 });
        const inviteUrlRaw = await page.locator('#invite-link-output').inputValue();
        expect(inviteUrlRaw).toContain('invite=');
        const inviteUrl = new URL(inviteUrlRaw);
        const inviteToken =
            inviteUrl.searchParams.get('invite') ||
            new URLSearchParams(inviteUrl.hash.replace(/^#/, '')).get('invite');
        expect(inviteToken).toBeTruthy();

        // 3. User B logs in via OIDC in an isolated browser context with the ?invite= link
        const baseURL = new URL(page.url()).origin;
        const inviteeContext = await browser.newContext({ baseURL });
        const inviteePage = await inviteeContext.newPage();
        try {
            await loginViaMockOIDC(inviteePage, {
                email: inviteeEmail,
                name: 'E2E Bokförare',
                returnTo: `/?invite=${encodeURIComponent(inviteToken!)}`,
            });

            await expect(inviteePage.locator('#company-name')).toContainText(companyName, { timeout: 15_000 });
            await expect(inviteePage.locator('#current-role')).toContainText('Bokförare');
        } finally {
            await inviteeContext.close();
        }

        // 4. Verify User A sees User B in company users table, then clean up test company
        await page.reload();
        await waitForAppReady(page);
        await navigateToPanel(page, 'company-settings-panel');
        await expect(page.locator('#company-users-tbody')).toContainText(inviteeEmail, { timeout: 10_000 });

        await deleteActiveCompanyViaUI(page);

        // 5. Verify the noop email provider logged that the invitation email would have been sent
        const expectedEmailLog = `Omitting sending email with subject Inbjudan till ${companyName} på Kvittoburken to ${inviteeEmail}`;
        await waitForServerLogLine(expectedEmailLog);
    });
});
