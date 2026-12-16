import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { HeaderHandler } from './header.js';
import { Role } from './auth.js';
import { I18n } from './i18n.js';

describe('HeaderHandler', () => {
    beforeEach(() => {
        document.body.innerHTML = `
            <header class="main-header" id="main-header">
                <div class="header-brand-group">
                    <h1><span id="company-name"></span> <a id="company-settings" href="#"></a></h1>
                </div>
                <div class="header-metadata-group">
                    <p><span data-i18n="USER"></span> <span id="user"></span></p>
                    <p><span data-i18n="ROLE"></span> <span id="current-role"></span></p>
                    <button type="button" id="theme-toggle-btn"></button>
                </div>
            </header>
        `;
        vi.spyOn(I18n, 't').mockImplementation((key: string) => {
            if (key === 'ROLE_ADMIN') return 'Administratör';
            return key;
        });
    });

    afterEach(() => {
        vi.restoreAllMocks();
        document.body.innerHTML = '';
    });

    it('displays local user name and hides role wrapper when no company is selected', async () => {
        const authManager = {
            getUser: vi.fn().mockResolvedValue({ id: 'local-user', name: 'Kristofer Tingdahl' }),
            getRole: vi.fn().mockReturnValue(Role.ADMIN),
        } as any;
        const companyManager = {
            getCompanyDetails: vi.fn().mockReturnValue(null),
            getCompanyId: vi.fn().mockReturnValue(null),
        } as any;
        const pageManager = { showPanel: vi.fn() } as any;

        const handler = new HeaderHandler(authManager, companyManager, pageManager);
        await handler.refresh();

        const userEl = document.getElementById('user')!;
        const roleEl = document.getElementById('current-role')!;
        expect(userEl.innerText).toBe('Kristofer Tingdahl');
        expect(userEl.parentElement!.style.display).not.toBe('none');
        expect(roleEl.parentElement!.style.display).toBe('none');
        expect(roleEl.innerText).toBe('');
    });

    it('displays user name, company name, and admin role when a company is selected', async () => {
        const authManager = {
            getUser: vi.fn().mockResolvedValue({ id: 'local-user', name: 'Kristofer Tingdahl' }),
            getRole: vi.fn().mockReturnValue(Role.ADMIN),
        } as any;
        const companyManager = {
            getCompanyDetails: vi.fn().mockReturnValue({ id: '123', name: 'Min Firma AB' }),
            getCompanyId: vi.fn().mockReturnValue('123'),
        } as any;
        const pageManager = { showPanel: vi.fn() } as any;

        const handler = new HeaderHandler(authManager, companyManager, pageManager);
        await handler.refresh();

        const userEl = document.getElementById('user')!;
        const roleEl = document.getElementById('current-role')!;
        const companyNameEl = document.getElementById('company-name')!;
        expect(companyNameEl.innerText).toBe('Min Firma AB');
        expect(userEl.innerText).toBe('Kristofer Tingdahl');
        expect(userEl.parentElement!.style.display).not.toBe('none');
        expect(roleEl.innerText).toBe('Administratör');
        expect(roleEl.parentElement!.style.display).not.toBe('none');
    });

    it('hides both user and role wrappers when user is null', async () => {
        const authManager = {
            getUser: vi.fn().mockResolvedValue(null),
            getRole: vi.fn().mockReturnValue(null),
        } as any;
        const companyManager = {
            getCompanyDetails: vi.fn().mockReturnValue(null),
            getCompanyId: vi.fn().mockReturnValue(null),
        } as any;
        const pageManager = { showPanel: vi.fn() } as any;

        const handler = new HeaderHandler(authManager, companyManager, pageManager);
        await handler.refresh();

        const userEl = document.getElementById('user')!;
        const roleEl = document.getElementById('current-role')!;
        expect(userEl.parentElement!.style.display).toBe('none');
        expect(roleEl.parentElement!.style.display).toBe('none');
        expect(userEl.innerText).toBe('');
        expect(roleEl.innerText).toBe('');
    });
});
