import { test, expect } from '@playwright/test';

test.describe('Panel & Viewport Responsiveness', () => {
    test.beforeEach(async ({ page }) => {
        await page.route('**/auth-config*.json', async (route) => {
            await route.fulfill({
                status: 200,
                contentType: 'application/json',
                body: JSON.stringify({
                    auth_providers: [
                        {
                            id: 'google',
                            name: 'Google',
                            authority: 'https://accounts.google.com',
                            client_id: 'test-client-id',
                        },
                    ],
                }),
            });
        });

        await page.goto('/');
        await page.waitForLoadState('domcontentloaded');
    });

    test('should not have horizontal document body overflow', async ({ page }) => {
        // Evaluate horizontal overflow: scrollWidth must equal clientWidth
        const hasHorizontalOverflow = await page.evaluate(() => {
            const docWidth = document.documentElement.clientWidth;
            const bodyScrollWidth = document.body.scrollWidth;
            return bodyScrollWidth > docWidth + 1; // 1px tolerance for subpixel rounding
        });

        expect(hasHorizontalOverflow).toBe(false);
    });

    test('modal dialogs must fit within viewport bounds on both mobile and desktop', async ({ page, isMobile }) => {
        // Show account-modal to verify sizing
        await page.evaluate(() => {
            const modal = document.getElementById('account-modal');
            if (modal) modal.classList.remove('hidden');
        });

        const modalOverlay = page.locator('#account-modal');
        const modalCard = page.locator('#account-modal .modal-card');

        await expect(modalOverlay).toBeVisible();
        await expect(modalCard).toBeVisible();

        const viewportSize = page.viewportSize();
        const cardBox = await modalCard.boundingBox();

        expect(cardBox).not.toBeNull();
        if (viewportSize && cardBox) {
            // Card width must not exceed viewport width
            expect(cardBox.width).toBeLessThanOrEqual(viewportSize.width);
            // Card height must not exceed viewport height
            expect(cardBox.height).toBeLessThanOrEqual(viewportSize.height);
        }

        // Close modal
        await page.evaluate(() => {
            const modal = document.getElementById('account-modal');
            if (modal) modal.classList.add('hidden');
        });
        await expect(modalOverlay).toHaveClass(/hidden/);
    });

    test('table containers should be responsive', async ({ page }) => {
        // Verify all .table-responsive wrappers have overflow-x enabled
        const tableResponsiveCount = await page.locator('.table-responsive').count();
        expect(tableResponsiveCount).toBeGreaterThan(0);

        const hasOverflowHandling = await page.evaluate(() => {
            const containers = document.querySelectorAll('.table-responsive');
            return Array.from(containers).every((el) => {
                const style = window.getComputedStyle(el);
                return style.overflowX === 'auto' || style.overflowX === 'scroll';
            });
        });

        expect(hasOverflowHandling).toBe(true);
    });

    test('privacy policy page (/privacy) is fully responsive', async ({ page }) => {
        await page.goto('/privacy');
        await page.waitForLoadState('domcontentloaded');

        // Check horizontal overflow
        const hasOverflow = await page.evaluate(() => {
            const docWidth = document.documentElement.clientWidth;
            const bodyWidth = document.body.scrollWidth;
            return bodyWidth > docWidth + 1;
        });
        expect(hasOverflow).toBe(false);

        // Header logo and back button are visible
        await expect(page.locator('.privacy-header')).toBeVisible();
        await expect(page.locator('.privacy-logo')).toBeVisible();
        await expect(page.locator('.privacy-btn')).toBeVisible();
    });
});
