import { test, expect, getApiUrl, triggerCron, waitForAppReady } from '../helpers';

test.describe('Deployment Smoke Tests', () => {
    test('exposes server capabilities and enforces authentication on protected APIs', async ({ page, request }) => {
        const capsResp = await request.get(getApiUrl('/api/v1/capabilities'));
        expect(capsResp.ok()).toBe(true);
        const caps = await capsResp.json();
        expect(caps).toMatchObject({
            mode: 'server',
            multi_user: true,
            auth_required: true,
        });
        expect(typeof caps.skattekonto_enabled).toBe('boolean');

        const unauthCompanies = await request.get(getApiUrl('/api/v1/companies'));
        expect(unauthCompanies.status()).toBe(401);

        await page.goto('/');
        await waitForAppReady(page);
        await expect(page.locator('#sign-in-panel')).toBeVisible();
        await expect(page.locator('#sign-in-buttons-container a, #sign-in-buttons-container button, #sign-in-link').first()).toBeVisible();
    });

    test('protects /api/cron with CRON_SECRET', async ({ request }) => {
        const badResp = await request.get(getApiUrl('/api/cron'), {
            headers: { Authorization: 'Bearer wrong-cron-secret' },
        });
        expect([401, 403]).toContain(badResp.status());

        if (process.env.CRON_SECRET) {
            const ok = await triggerCron(request, { path: '/api/cron' });
            expect(ok).toBe(true);
        }
    });
});
