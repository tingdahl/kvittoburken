import { request } from '@playwright/test';
import { execFileSync, spawn, type ChildProcess } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { waitForBackendHealth } from '@tingdahl/tsutils/e2e';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const repoRoot = path.resolve(__dirname, '..', '..');
export const RUNTIME_STATE_FILE = path.join(__dirname, '.runtime-state.json');

function resolveGoBinary(): string {
    if (process.env.GO_BIN) {
        return process.env.GO_BIN;
    }
    try {
        execFileSync('go', ['version'], { stdio: 'ignore' });
        return 'go';
    } catch {
        if (fs.existsSync('/snap/bin/go')) {
            return '/snap/bin/go';
        }
    }
    throw new Error('Unable to locate go binary (set GO_BIN or add go to PATH)');
}

async function waitForFile(filePath: string, timeoutMs: number, childExited: () => boolean): Promise<string> {
    const deadline = Date.now() + timeoutMs;
    while (Date.now() < deadline) {
        if (childExited()) {
            throw new Error('Desktop backend process exited before writing launch URL file');
        }
        if (fs.existsSync(filePath)) {
            const content = fs.readFileSync(filePath, 'utf8').trim();
            if (content.length > 0) {
                return content;
            }
        }
        await new Promise((r) => setTimeout(r, 100));
    }
    throw new Error(`Timed out waiting for launch URL file at ${filePath}`);
}

async function runDeploymentGlobalSetup(): Promise<void> {
    const baseUrl = (process.env.E2E_BASE_URL || process.env.DEPLOY_URL || '').replace(/\/+$/, '');
    const apiBase = (process.env.E2E_API_URL || process.env.API_URL || baseUrl).replace(/\/+$/, '');
    const healthKey = process.env.HEALTHCHECK_API_KEY || '';
    const isLoopback = /^https?:\/\/(127\.0\.0\.1|localhost)(:\d+)?$/i.test(apiBase);

    const ctx = await request.newContext({ ignoreHTTPSErrors: true });
    try {
        if (healthKey) {
            await waitForBackendHealth(ctx, `${apiBase}/api/v1/health`, {
                headers: { 'X-API-Key': healthKey },
            });
            return;
        }
        if (isLoopback) {
            await waitForBackendHealth(ctx, `${apiBase}/api/v1/status`);
            return;
        }

        // Public capabilities endpoint serves as readiness check on remote deployments
        for (let attempt = 1; attempt <= 6; attempt++) {
            try {
                const resp = await ctx.get(`${apiBase}/api/v1/capabilities`, { timeout: 15_000 });
                if (resp.ok()) {
                    const body = await resp.json().catch(() => null);
                    if (body && typeof body.mode === 'string') {
                        return;
                    }
                }
            } catch {
                // Retry below
            }
            if (attempt < 6) {
                await new Promise((r) => setTimeout(r, 2000));
            }
        }
        throw new Error(`Deployment did not become ready at ${apiBase}/api/v1/capabilities`);
    } finally {
        await ctx.dispose();
    }
}

export default async function globalSetup(): Promise<() => Promise<void>> {
    if (process.env.E2E_BASE_URL || process.env.DEPLOY_URL) {
        await runDeploymentGlobalSetup();
        return async () => {};
    }

    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'kvittoburken-e2e-desktop-'));
    const binPath = process.env.E2E_DESKTOP_BIN || path.join(tmpDir, 'kvittoburken-desktop');
    const dbPath = path.join(tmpDir, 'e2e.db');
    const launchUrlFile = path.join(tmpDir, 'launch-url.txt');

    if (!process.env.E2E_DESKTOP_BIN) {
        const goBin = resolveGoBinary();
        execFileSync(goBin, ['-C', path.join(repoRoot, 'desktop'), 'build', '-o', binPath, '.'], {
            cwd: repoRoot,
            env: {
                ...process.env,
                CGO_ENABLED: '0',
            },
            stdio: 'inherit',
        });
    }

    let exited = false;
    let logs = '';
    const child: ChildProcess = spawn(
        binPath,
        ['--no-ui', '--no-browser', '--file', dbPath, '--listen', '127.0.0.1:0', '--launch-url-file', launchUrlFile],
        {
            cwd: repoRoot,
            env: {
                ...process.env,
                HOME: tmpDir,
                XDG_CONFIG_HOME: path.join(tmpDir, 'config'),
                XDG_DATA_HOME: path.join(tmpDir, 'data'),
                XDG_DOCUMENTS_DIR: path.join(tmpDir, 'docs'),
            },
            stdio: ['ignore', 'pipe', 'pipe'],
        }
    );

    child.stdout?.on('data', (chunk) => {
        logs += chunk.toString();
    });
    child.stderr?.on('data', (chunk) => {
        logs += chunk.toString();
    });
    child.on('exit', () => {
        exited = true;
    });

    const cleanup = async () => {
        if (!exited && child.pid) {
            child.kill('SIGTERM');
            await new Promise<void>((resolve) => {
                const timer = setTimeout(() => {
                    if (!exited) {
                        child.kill('SIGKILL');
                    }
                    resolve();
                }, 5000);
                child.once('exit', () => {
                    clearTimeout(timer);
                    resolve();
                });
            });
        }
        try {
            fs.rmSync(RUNTIME_STATE_FILE, { force: true });
        } catch {
            // ignore
        }
        try {
            fs.rmSync(tmpDir, { recursive: true, force: true });
        } catch {
            // ignore
        }
    };

    try {
        const launchUrl = await waitForFile(launchUrlFile, 20_000, () => exited);
        const parsed = new URL(launchUrl);
        const origin = parsed.origin;

        const ctx = await request.newContext();
        try {
            await waitForBackendHealth(ctx, `${origin}/api/v1/status`);
        } finally {
            await ctx.dispose();
        }

        process.env.E2E_DESKTOP_ORIGIN = origin;
        process.env.E2E_DESKTOP_LAUNCH_URL = launchUrl;
        process.env.E2E_DESKTOP_DB_PATH = dbPath;

        fs.writeFileSync(
            RUNTIME_STATE_FILE,
            JSON.stringify({ origin, launchUrl, dbPath }, null, 2),
            'utf8'
        );

        return cleanup;
    } catch (err) {
        console.error('Desktop E2E startup logs:\n', logs);
        await cleanup();
        throw err;
    }
}
