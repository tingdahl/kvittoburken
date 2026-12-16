import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { AuthManager, Role, roleToString, SignInPanelHandler, AUTH_ERROR_LOGIN_NOT_REQUESTED } from './auth.js';
import { setCapabilitiesForTest } from './capabilities.js';
import { I18n } from './i18n.js';
import { users } from '../proto/compiled_proto.js';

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

describe('Login nonce and callback security', () => {
    beforeEach(() => {
        localStorage.clear();
        sessionStorage.clear();
    });

    it('builds login return_to with current session login nonce', () => {
        const auth = new AuthManager();
        const returnTo = auth.buildLoginReturnTo();
        const nonce = sessionStorage.getItem('login_nonce');
        expect(nonce).toBeTruthy();
        expect(returnTo).toContain(`login_nonce=${nonce}`);
    });

    it('rejects sign-in token if login nonce is missing or mismatched', () => {
        const auth = new AuthManager();
        sessionStorage.setItem('login_nonce', 'valid-nonce-123');

        // URL contains token but mismatched nonce
        window.history.replaceState({}, '', '/?login_nonce=wrong-nonce#token=test.jwt.token');

        const ok = auth.checkUrlForToken();
        expect(ok).toBe(false);
        expect(auth.getLastAuthError()).toBe(AUTH_ERROR_LOGIN_NOT_REQUESTED);
        expect(auth.getAuthToken()).toBeNull();
    });

    it('accepts sign-in token if login nonce matches sessionStorage', () => {
        const auth = new AuthManager();
        sessionStorage.setItem('login_nonce', 'valid-nonce-123');

        window.history.replaceState({}, '', '/?login_nonce=valid-nonce-123#token=valid.jwt.token');

        const ok = auth.checkUrlForToken();
        expect(ok).toBe(true);
        expect(auth.getLastAuthError()).toBeNull();
        expect(auth.getAuthToken()).toBe('valid.jwt.token');
    });

    afterEach(() => {
        setCapabilitiesForTest(null);
        vi.restoreAllMocks();
    });

    it('skips OIDC config fetch in local mode, establishes session, and returns empty auth headers', async () => {
        const localUserBytes = users.UserProtoRow.encode(users.UserProtoRow.fromObject({
            id: 'local-user',
            name: 'Kristofer Tingdahl',
        })).finish();

        const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation(async (input: any) => {
            const url = String(input);
            if (url.endsWith('/api/v1/capabilities')) {
                return new Response(JSON.stringify({
                    mode: 'local',
                    multi_user: false,
                    auth_required: false,
                }), { status: 200, headers: { 'Content-Type': 'application/json' } });
            }
            if (url.endsWith('/api/v1/users/me')) {
                return new Response(new Uint8Array(localUserBytes).buffer, { status: 200 });
            }
            throw new Error(`unexpected fetch URL: ${url}`);
        });

        const auth = new AuthManager();
        await auth.init();

        expect(fetchSpy).toHaveBeenCalledTimes(1);
        expect(String(fetchSpy.mock.calls[0][0])).toContain('/api/v1/capabilities');

        const ok = await auth.establishSession();
        expect(ok).toBe(true);
        expect(auth.getUser()?.name).toBe('Kristofer Tingdahl');
        expect(await auth.getAuthHeaders()).toEqual({});
    });

    it('returns Bearer header when server token is present and empty when absent', async () => {
        setCapabilitiesForTest({ mode: 'server', auth_required: true, multi_user: true });
        const auth = new AuthManager();
        expect(await auth.getAuthHeaders()).toEqual({});

        const jwtPayload = btoa(JSON.stringify({ exp: Math.floor(Date.now() / 1000) + 3600 }));
        const token = `hdr.${jwtPayload}.sig`;
        auth.setAuthToken(token);
        expect(await auth.getAuthHeaders()).toEqual({ Authorization: `Bearer ${token}` });
    });

    it('decodes int64 tenantRoles map keys so getRole resolves company roles', async () => {
        const msg = users.UserProtoRow.fromObject({
            id: 'user-1',
            email: 'test@example.com',
            name: 'Test User',
            tenantRoles: {
                '100001': Role.ADMIN,
                '100002': Role.READER,
            },
        });
        const encoded = users.UserProtoRow.encode(msg).finish();

        const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue({
            ok: true,
            arrayBuffer: async () => new Uint8Array(encoded).buffer,
        } as Response);

        try {
            const jwtPayload = btoa(JSON.stringify({ exp: Math.floor(Date.now() / 1000) + 3600 }));
            localStorage.setItem('auth_token', `hdr.${jwtPayload}.sig`);
            const auth = new AuthManager();
            await auth.refreshCurrentUser();

            expect(auth.getRole('100001')).toBe(Role.ADMIN);
            expect(auth.getRole(100002)).toBe(Role.READER);
            expect(auth.getRole('999999')).toBeNull();
        } finally {
            fetchSpy.mockRestore();
        }
    });
});
