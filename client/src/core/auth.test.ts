import { describe, it, expect, beforeEach, vi } from 'vitest';
import { AuthManager, Role, roleToString, SignInPanelHandler } from './auth.js';
import { I18n } from './i18n.js';

describe('auth roleToString', () => {
    it('formats roles correctly', () => {
        I18n.setTranslations({
            ROLE_ADMIN: 'Administrator',
            ROLE_CONTRIBUTOR: 'Medarbetare',
            ROLE_READER: 'Läsare',
            ROLE_EMPLOYEE: 'Anställd',
        });

        expect(roleToString(Role.ADMIN)).toBe('Administrator');
        expect(roleToString(Role.CONTRIBUTOR)).toBe('Medarbetare');
        expect(roleToString(Role.READER)).toBe('Läsare');
        expect(roleToString(Role.EMPLOYEE)).toBe('Anställd');
        expect(roleToString(null)).toBe('');
        expect(roleToString(undefined)).toBe('');
    });
});

describe('kvittoburken AuthManager', () => {
    beforeEach(() => {
        localStorage.clear();
        sessionStorage.clear();
    });

    it('returns typed Role from company roles mapping', () => {
        const auth = new AuthManager();
        (auth as any).user = {
            id: 'u1',
            email: 'user@test.com',
            companyRoles: {
                '500': Role.ADMIN,
                '600': Role.CONTRIBUTOR,
            },
        };

        expect(auth.getRole(500)).toBe(Role.ADMIN);
        expect(auth.getRole('600')).toBe(Role.CONTRIBUTOR);
        expect(auth.getRole(999)).toBeNull();
    });

    it('getIdToken returns stored auth token', async () => {
        const auth = new AuthManager();
        expect(await auth.getIdToken()).toBeNull();
        auth.setAuthToken('sample.jwt.token');
        expect(await auth.getIdToken()).toBe('sample.jwt.token');
    });

    it('getEmail returns user email', () => {
        const auth = new AuthManager();
        expect(auth.getEmail()).toBeNull();
        (auth as any).user = { email: 'test@company.se' };
        expect(auth.getEmail()).toBe('test@company.se');
    });
});

describe('SignInPanelHandler', () => {
    it('renders provider buttons into container', () => {
        document.body.innerHTML = `
            <div id="sign-in-panel">
                <div id="sign-in-buttons-container"></div>
            </div>
        `;

        const auth = new AuthManager();
        auth.setProviders([
            { id: 'google', name: 'Google' },
            { id: 'microsoft', name: 'Microsoft' },
        ]);

        const handler = new SignInPanelHandler(auth);
        handler.renderButtons();

        const buttons = document.querySelectorAll('.sso-sign-in-btn');
        expect(buttons.length).toBe(2);
    });
});
