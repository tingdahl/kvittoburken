import { defineConfig, devices } from '@playwright/test';

const isDeploymentTest = Boolean(process.env.E2E_BASE_URL || process.env.DEPLOY_URL);
const deploymentBaseURL = process.env.E2E_BASE_URL || process.env.DEPLOY_URL;

export default defineConfig({
    testDir: isDeploymentTest ? './e2e/deployment' : './e2e',
    testIgnore: isDeploymentTest ? undefined : ['**/deployment/**'],
    globalSetup: './e2e/global-setup.ts',
    fullyParallel: false,
    forbidOnly: !!process.env.CI,
    retries: process.env.CI ? (isDeploymentTest ? 2 : 1) : 0,
    workers: 1,
    reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : 'list',
    timeout: isDeploymentTest ? 60_000 : 45_000,
    expect: {
        timeout: 10_000,
    },
    use: {
        baseURL: isDeploymentTest ? deploymentBaseURL : undefined,
        trace: 'retain-on-failure',
        screenshot: 'only-on-failure',
        video: 'retain-on-failure',
    },
    projects: isDeploymentTest
        ? [
            {
                name: 'Desktop Chrome',
                use: {
                    ...devices['Desktop Chrome'],
                    viewport: { width: 1280, height: 800 },
                },
            },
        ]
        : [
            {
                name: 'Desktop Chrome',
                use: {
                    ...devices['Desktop Chrome'],
                    viewport: { width: 1280, height: 800 },
                },
            },
            {
                name: 'Desktop Firefox',
                use: {
                    ...devices['Desktop Firefox'],
                    viewport: { width: 1280, height: 800 },
                },
            },
            {
                name: 'Desktop Safari',
                use: {
                    ...devices['Desktop Safari'],
                    viewport: { width: 1280, height: 800 },
                },
            },
            {
                name: 'Mobile Chrome',
                use: {
                    ...devices['Pixel 5'],
                    viewport: { width: 390, height: 844 },
                },
            },
            {
                name: 'Mobile Firefox',
                use: {
                    ...devices['Desktop Firefox'],
                    viewport: { width: 390, height: 844 },
                    hasTouch: true,
                },
            },
            {
                name: 'Mobile Safari',
                use: {
                    ...devices['iPhone 13'],
                    viewport: { width: 390, height: 844 },
                },
            },
        ],
});
