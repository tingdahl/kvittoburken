import { test, expect, getDesktopRuntime, openDesktopApp } from './helpers';

test.describe('Desktop Local Session & Security Gate', () => {
    test('enforces local session gate and exposes unauthenticated status probe', async ({ request }) => {
        const { origin, launchUrl } = getDesktopRuntime();

        const unauthRoot = await request.get(`${origin}/`);
        expect(unauthRoot.status()).toBe(403);

        const badToken = await request.get(`${origin}/_local/auth?token=not-the-launch-token`);
        expect(badToken.status()).toBe(403);

        const statusResp = await request.get(`${origin}/api/v1/status`);
        expect(statusResp.status()).toBe(200);
        const statusBody = await statusResp.json();
        expect(statusBody.status).toBe('ok');

        const parsed = new URL(launchUrl);
        expect(parsed.pathname).toBe('/_local/auth');
        expect(parsed.searchParams.get('token')).toBeTruthy();
    });

    test('authenticates desktop browser session, shows OS user, and toggles theme across reload', async ({ page }) => {
        const { origin } = await openDesktopApp(page);

        await expect(page.locator('#sign-in-panel')).toBeHidden();
        await expect(page.locator('#user')).not.toHaveText('');

        const capsResp = await page.request.get(`${origin}/api/v1/capabilities`);
        expect(capsResp.ok()).toBe(true);
        const caps = await capsResp.json();
        expect(caps).toEqual({
            mode: 'local',
            multi_user: false,
            auth_required: false,
            skattekonto_enabled: false,
        });

        // Theme toggle switches data-theme on html and persists across reload
        const html = page.locator('html');
        const beforeTheme = await html.getAttribute('data-theme');
        await page.locator('#theme-toggle-btn').click();
        const afterTheme = await html.getAttribute('data-theme');
        expect(afterTheme).not.toBe(beforeTheme);
        expect(afterTheme === 'dark' || afterTheme === 'light').toBe(true);

        // Reload stays authenticated on / without re-opening launch token URL
        await page.reload();
        await expect(page.locator('#loading-state')).toBeHidden({ timeout: 15_000 });
        await expect(page.locator('#user')).not.toHaveText('');
        await expect(html).toHaveAttribute('data-theme', afterTheme!);
    });
});
