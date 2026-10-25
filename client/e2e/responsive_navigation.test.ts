import { test, expect } from '@playwright/test';

test.describe('Responsive Navigation & Drawer', () => {
    test.beforeEach(async ({ page }) => {
        // Mock /auth-config.json to ensure client initializes cleanly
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

    test('should show desktop sidebar and hide mobile toggle on desktop, and vice-versa on mobile', async ({ page, isMobile }) => {
        const toggle = page.locator('#mobile-menu-toggle');
        const sidebarContainer = page.locator('#sidebar-container');

        if (isMobile) {
            // Mobile viewport: toggle is visible, sidebar is off-canvas (not open)
            await expect(toggle).toBeVisible();
            await expect(sidebarContainer).not.toHaveClass(/open/);
        } else {
            // Desktop viewport: toggle is hidden, sidebar is visible in grid
            await expect(toggle).toBeHidden();
            await expect(sidebarContainer).toBeVisible();
        }
    });

    test('should open and close mobile drawer via hamburger toggle and close button on mobile', async ({ page, isMobile }) => {
        test.skip(!isMobile, 'Mobile-only drawer behavior test');

        const toggle = page.locator('#mobile-menu-toggle');
        const sidebarContainer = page.locator('#sidebar-container');
        const closeBtn = page.locator('#mobile-menu-close');
        const backdrop = page.locator('#sidebar-backdrop');

        // Initial state: drawer closed
        await expect(sidebarContainer).not.toHaveClass(/open/);
        await expect(backdrop).toHaveClass(/hidden/);

        // Open drawer
        await toggle.click();
        await expect(sidebarContainer).toHaveClass(/open/);
        await expect(backdrop).toHaveClass(/open/);
        await expect(toggle).toHaveAttribute('aria-expanded', 'true');

        // Close drawer via close button
        await closeBtn.click();
        await expect(sidebarContainer).not.toHaveClass(/open/);
        await expect(backdrop).not.toHaveClass(/open/);
        await expect(toggle).toHaveAttribute('aria-expanded', 'false');
    });

    test('should close mobile drawer when clicking backdrop overlay', async ({ page, isMobile }) => {
        test.skip(!isMobile, 'Mobile-only drawer behavior test');

        const toggle = page.locator('#mobile-menu-toggle');
        const sidebarContainer = page.locator('#sidebar-container');
        const backdrop = page.locator('#sidebar-backdrop');

        // Open drawer
        await toggle.click();
        await expect(sidebarContainer).toHaveClass(/open/);

        // Click outside on backdrop (force click in case of overlay)
        await backdrop.click({ position: { x: 300, y: 300 }, force: true });
        await expect(sidebarContainer).not.toHaveClass(/open/);
        await expect(backdrop).not.toHaveClass(/open/);
    });

    test('should close mobile drawer when pressing Escape key', async ({ page, isMobile }) => {
        test.skip(!isMobile, 'Mobile-only drawer behavior test');

        const toggle = page.locator('#mobile-menu-toggle');
        const sidebarContainer = page.locator('#sidebar-container');

        // Open drawer
        await toggle.click();
        await expect(sidebarContainer).toHaveClass(/open/);

        // Press Escape
        await page.keyboard.press('Escape');
        await expect(sidebarContainer).not.toHaveClass(/open/);
    });
});
