import { test as base, expect, type Page, type TestInfo } from '@playwright/test';
import { exec } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';

const execAsync = promisify(exec);
import {
    attachTraceLogging,
    getApiUrl,
    mockOIDCLogin as baseMockOIDCLogin,
    triggerCron,
    assertNoHorizontalOverflow,
} from '@tingdahl/tsutils/e2e';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const RUNTIME_STATE_FILE = path.join(__dirname, '.runtime-state.json');

export { expect, getApiUrl, triggerCron, assertNoHorizontalOverflow };

export const test = base.extend<{ autoTraceLog: void }>({
    autoTraceLog: [
        async ({ page }, use) => {
            attachTraceLogging(page);
            await use();
        },
        { auto: true },
    ],
});

export interface DesktopRuntime {
    origin: string;
    launchUrl: string;
    dbPath: string;
}

export function getDesktopRuntime(): DesktopRuntime {
    if (process.env.E2E_DESKTOP_ORIGIN && process.env.E2E_DESKTOP_LAUNCH_URL) {
        return {
            origin: process.env.E2E_DESKTOP_ORIGIN,
            launchUrl: process.env.E2E_DESKTOP_LAUNCH_URL,
            dbPath: process.env.E2E_DESKTOP_DB_PATH || '',
        };
    }
    if (fs.existsSync(RUNTIME_STATE_FILE)) {
        return JSON.parse(fs.readFileSync(RUNTIME_STATE_FILE, 'utf8')) as DesktopRuntime;
    }
    throw new Error('Desktop E2E runtime state not initialized');
}

export function uniqueName(prefix: string, testInfo?: TestInfo): string {
    const projectSlug = testInfo ? testInfo.project.name.replace(/[^a-z0-9]+/gi, '-').toLowerCase() : 'e2e';
    const rand = Math.random().toString(36).slice(2, 7);
    return `${prefix}-${projectSlug}-${Date.now()}-${rand}`;
}

export async function waitForAppReady(page: Page): Promise<void> {
    await expect(page.locator('#loading-state')).toBeHidden({ timeout: 20_000 });
    await expect(page.locator('#main-content > [id$="-panel"]:visible')).toHaveCount(1, { timeout: 20_000 });
}

/**
 * Authenticates the browser context against the local desktop launch URL and waits for UI readiness.
 */
export async function openDesktopApp(page: Page): Promise<DesktopRuntime> {
    const runtime = getDesktopRuntime();
    await page.goto(runtime.launchUrl);
    await page.waitForURL((url) => url.origin === runtime.origin && url.pathname.startsWith('/app'));
    await waitForAppReady(page);
    await expect(page.locator('#user')).not.toHaveText('');
    return runtime;
}

export interface LoginViaMockOIDCOptions {
    email: string;
    name?: string;
    provider?: string;
    returnTo?: string;
    secret?: string;
}

/**
 * Accepts a blocking SaaS terms consent modal if one is shown during app initialization.
 */
export async function acceptTermsConsentIfPresent(page: Page): Promise<void> {
    const overlay = page.locator('#saas-terms-overlay');
    const activePanel = page.locator('#main-content > [id$="-panel"]:visible');

    await expect(overlay.or(activePanel).first()).toBeVisible({ timeout: 20_000 });
    if (await overlay.isVisible()) {
        const checkbox = overlay.locator('.saas-terms-checkbox');
        const acceptBtn = overlay.locator('.saas-terms-btn-accept');
        await expect(acceptBtn).toBeDisabled();
        await checkbox.check();
        await expect(acceptBtn).toBeEnabled();
        await acceptBtn.click();
        await expect(overlay).toBeHidden({ timeout: 15_000 });
    }
}

/**
 * Performs a real OIDC login against the testendpoints mockidp while preserving login_nonce CSRF protection.
 */
export async function loginViaMockOIDC(page: Page, options: LoginViaMockOIDCOptions): Promise<void> {
    const initialPath = options.returnTo || '/';
    await page.goto(initialPath);
    await page.waitForLoadState('domcontentloaded');

    // Ensure sessionStorage has the tab login_nonce expected by @tingdahl/tsutils/auth
    const nonce = await page.evaluate(() => {
        let existing = window.sessionStorage.getItem('login_nonce');
        if (!existing) {
            existing = Math.random().toString(36).slice(2) + Date.now().toString(36);
            window.sessionStorage.setItem('login_nonce', existing);
        }
        return existing;
    });

    const targetUrl = new URL(initialPath, page.url());
    targetUrl.searchParams.set('login_nonce', nonce);

    await baseMockOIDCLogin(page, {
        email: options.email,
        name: options.name,
        provider: options.provider,
        returnTo: `${targetUrl.pathname}${targetUrl.search}`,
        apiBaseUrl: process.env.E2E_API_URL || process.env.API_URL,
        secret: options.secret,
    });

    await acceptTermsConsentIfPresent(page);
    await waitForAppReady(page);
    await expect(page.locator('#sign-in-panel')).toBeHidden({ timeout: 15_000 });
}

/**
 * Navigates to a sidebar panel cleanly on both desktop and mobile viewports.
 */
export async function navigateToPanel(page: Page, panelId: string): Promise<void> {
    const panel = page.locator(`#${panelId}`);
    const sidebarNav = page.locator('nav.sidebar');
    if (
        (await panel.isVisible()) &&
        (await sidebarNav.evaluate((el) => el.classList.contains('menu-disabled')))
    ) {
        return;
    }

    await expect(sidebarNav).not.toHaveClass(/\bmenu-disabled\b/, { timeout: 15_000 });

    const viewport = page.viewportSize();
    const isMobile = (viewport?.width ?? 1280) < 768;

    if (isMobile) {
        const sidebar = page.locator('#sidebar-container');
        if (!(await sidebar.evaluate((el) => el.classList.contains('open')))) {
            await page.locator('#mobile-menu-toggle').click();
            await expect(sidebar).toHaveClass(/\bopen\b/);
        }
    }

    const link = page.locator(`.sidebar-item a[page="${panelId}"]`);
    // The app may still be auto-expanding the selected category (e.g. right after a reload);
    // give it a moment so that toggling below doesn't collapse an already-expanding menu.
    const alreadyVisible = await link.waitFor({ state: 'visible', timeout: 2_000 }).then(() => true, () => false);
    if (!alreadyVisible) {
        // Expand its sibling .sidebar-item-container if collapsed
        const container = page.locator(`.sidebar-item-container:has(a[page="${panelId}"])`);
        await container.evaluate((el) => {
            const prev = el.previousElementSibling as HTMLElement | null;
            prev?.click();
        });
        await expect(link).toBeVisible();
    }

    await link.click();
    await expect(panel).toBeVisible({ timeout: 15_000 });
}

/**
 * Creates a new company via select-company-panel and waits until it becomes active.
 */
export async function createCompanyViaUI(page: Page, companyName: string): Promise<void> {
    await waitForAppReady(page);
    const selectPanel = page.locator('#select-company-panel');
    if (!(await selectPanel.isVisible())) {
        await navigateToPanel(page, 'select-company-panel');
    }
    await page.locator('#new-company-name-input').fill(companyName);
    await page.locator('#create-company-button').click();
    await expect(page.locator('#company-name')).toContainText(companyName, { timeout: 15_000 });
}

/**
 * Confirms an active @tingdahl/tsutils showConfirmationDialog modal.
 */
export async function confirmModal(page: Page, phrase?: string): Promise<void> {
    const overlay = page.locator('.confirm-modal-overlay');
    await expect(overlay).toBeVisible({ timeout: 10_000 });

    const phraseInput = overlay.locator('.confirm-modal-card input[type="text"]');
    if ((await phraseInput.count()) > 0) {
        const toType = phrase || (await phraseInput.getAttribute('placeholder')) || '';
        await phraseInput.fill(toType);
    }

    const confirmBtn = overlay.locator('.confirm-modal-actions .btn-danger');
    await expect(confirmBtn).toBeEnabled();
    await confirmBtn.click();
    await expect(overlay).toBeHidden({ timeout: 10_000 });
}

/**
 * Selects an accounting account inside a transaction mutation row combobox.
 */
export async function selectAccountInRow(page: Page, rowIndex: number, accountNumber: string): Promise<void> {
    const row = page.locator('#tx-editor-mutations-body tr.mutation-row').nth(rowIndex);
    const input = row.locator('.combobox-input');
    await input.click();
    await input.fill(accountNumber);
    const option = row.locator('.combobox-option').filter({ hasText: accountNumber }).first();
    await expect(option).toBeVisible({ timeout: 5_000 });
    await option.click();
}

/**
 * Books a balanced 2-row manual journal entry via add-transaction-panel.
 */
export async function bookManualTransactionViaUI(
    page: Page,
    options: {
        date: string;
        description: string;
        debitAccount: string;
        creditAccount: string;
        amount: string;
    }
): Promise<void> {
    await navigateToPanel(page, 'add-transaction-panel');
    await page.locator('#btn-toggle-workflow-picker').click();
    await page.locator('button.workflow-picker-item[data-wf-id="manual"]').click();

    await expect(page.locator('#tx-editor-date')).toBeVisible({ timeout: 10_000 });
    await page.locator('#tx-editor-date').fill(options.date);
    await page.locator('#tx-editor-desc').fill(options.description);

    await selectAccountInRow(page, 0, options.debitAccount);
    const row0Amounts = page.locator('#tx-editor-mutations-body tr.mutation-row').nth(0).locator('input.mutation-amount-input');
    await row0Amounts.nth(0).focus();
    await row0Amounts.nth(0).fill(options.amount);

    await selectAccountInRow(page, 1, options.creditAccount);
    const row1Amounts = page.locator('#tx-editor-mutations-body tr.mutation-row').nth(1).locator('input.mutation-amount-input');
    // Focus first so the editor's auto-balance focus listener runs before fill() clears the field.
    await row1Amounts.nth(1).focus();
    await row1Amounts.nth(1).fill(options.amount);

    const saveBtn = page.locator('#tx-save-button');
    await expect(saveBtn).toBeEnabled({ timeout: 10_000 });
    await saveBtn.click();
    await expect(page.locator('#transactions-panel')).toBeVisible({ timeout: 15_000 });
}

/**
 * Uploads an in-memory file to the inbox dropzone and returns its unassigned card locator.
 */
export async function uploadInboxFileViaUI(
    page: Page,
    file: { name: string; mimeType: string; buffer: Buffer }
): Promise<void> {
    await navigateToPanel(page, 'inbox-panel');
    await page.locator('#inbox-file-input').setInputFiles(file);
    await expect(
        page.locator('#inbox-gallery-container .unassigned-card').filter({ hasText: file.name })
    ).toBeVisible({ timeout: 15_000 });
}

/**
 * Deletes the currently active company from company-settings-panel.
 */
export async function deleteActiveCompanyViaUI(page: Page): Promise<void> {
    await navigateToPanel(page, 'company-settings-panel');
    await page.locator('#delete-company-button').click();
    await confirmModal(page);
    await expect(page.locator('#company-name')).toHaveText('', { timeout: 15_000 });
    await navigateToPanel(page, 'select-company-panel');
}

/**
 * Minimal valid 1x1 PNG image buffer for inbox file upload tests.
 */
export function makeMinimalPngBuffer(): Buffer {
    return Buffer.from(
        'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
        'base64'
    );
}

/**
 * Minimal valid single-page PDF buffer for inbox upload and viewer tests.
 */
export function makeMinimalPdfBuffer(label: string = 'Kvittoburken E2E Receipt'): Buffer {
    const text = label.replace(/[()\\]/g, '');
    const stream = `BT /F1 12 Tf 72 720 Td (${text}) Tj ET\n`;
    const objects = [
        '1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n',
        '2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n',
        '3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>\nendobj\n',
        `4 0 obj\n<< /Length ${Buffer.byteLength(stream, 'utf8')} >>\nstream\n${stream}endstream\nendobj\n`,
        '5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n',
    ];
    let pdf = '%PDF-1.4\n';
    const offsets: number[] = [0];
    for (const obj of objects) {
        offsets.push(Buffer.byteLength(pdf, 'utf8'));
        pdf += obj;
    }
    const xrefOffset = Buffer.byteLength(pdf, 'utf8');
    pdf += `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n`;
    for (let i = 1; i <= objects.length; i++) {
        pdf += `${String(offsets[i]).padStart(10, '0')} 00000 n \n`;
    }
    pdf += `trailer\n<< /Size ${objects.length + 1} /Root 1 0 R >>\nstartxref\n${xrefOffset}\n%%EOF\n`;
    return Buffer.from(pdf, 'utf8');
}

export interface WaitForServerLogLineOptions {
    timeoutMs?: number;
    pollIntervalMs?: number;
}

/**
 * Polls the generic E2E_SERVER_LOG_CMD hook until the server log output contains expectedSubstring.
 */
export async function waitForServerLogLine(
    expectedSubstring: string,
    options: WaitForServerLogLineOptions = {}
): Promise<string> {
    const logCmd = process.env.E2E_SERVER_LOG_CMD?.trim();
    if (!logCmd) {
        throw new Error(`E2E_SERVER_LOG_CMD is not set; cannot verify server log line: "${expectedSubstring}"`);
    }

    const timeoutMs = options.timeoutMs ?? Number(process.env.E2E_SERVER_LOG_TIMEOUT_MS || 10_000);
    const pollIntervalMs = options.pollIntervalMs ?? Number(process.env.E2E_SERVER_LOG_POLL_MS || 500);
    const deadline = Date.now() + timeoutMs;

    let lastOutput = '';
    let lastError = '';

    while (true) {
        try {
            const { stdout, stderr } = await execAsync(logCmd, { maxBuffer: 10 * 1024 * 1024 });
            lastOutput = `${stdout}\n${stderr}`;
            lastError = '';
            if (lastOutput.includes(expectedSubstring)) {
                return lastOutput;
            }
        } catch (err) {
            lastError = err instanceof Error ? err.message : String(err);
        }

        const remainingMs = deadline - Date.now();
        if (remainingMs <= 0) {
            break;
        }
        await new Promise((resolve) => setTimeout(resolve, Math.min(pollIntervalMs, remainingMs)));
    }

    const tail = lastOutput.slice(-2000);
    const errDetail = lastError ? `\nLast command error: ${lastError}` : '';
    throw new Error(
        `Timed out after ${timeoutMs}ms waiting for server log line "${expectedSubstring}" via E2E_SERVER_LOG_CMD (${logCmd}).${errDetail}\nLast log output (tail):\n${tail}`
    );
}
