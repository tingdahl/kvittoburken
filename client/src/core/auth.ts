import {
    AuthManager as BaseAuthManager,
    SignInPanelHandler as BaseSignInPanelHandler,
    GOOGLE_SVG_ICON,
    MICROSOFT_SVG_ICON,
    APPLE_SVG_ICON,
    SSO_GENERIC_SVG_ICON,
    getProviderIconSVG,
    AUTH_ERROR_LOGIN_NOT_REQUESTED,
    getOrCreateLoginNonce,
    buildLoginReturnTo,
    extractTokenFromUrl,
    type AuthProviderPublic,
    type OIDCConfig,
    type AuthErrorDetails,
    type InviteResult,
} from "@tingdahl/tsutils/auth";
import { users } from "../proto/compiled_proto.js";
import { I18n } from "./i18n.js";
import {
    getAuthBearerString,
    HEADER_AUTHORIZATION,
    AUTH_CONFIG_PATH,
    API_USERS_ME_PATH,
    API_BASE_URL,
} from "./common.js";
import { CacheSync, CACHE_DOMAIN_USERS, CACHE_DOMAIN_ALL } from "./cache_sync.js";
import { getCapabilities, loadCapabilities } from "./capabilities.js";

export {
    GOOGLE_SVG_ICON,
    MICROSOFT_SVG_ICON,
    APPLE_SVG_ICON,
    SSO_GENERIC_SVG_ICON,
    getProviderIconSVG,
    AUTH_ERROR_LOGIN_NOT_REQUESTED,
    getOrCreateLoginNonce,
    buildLoginReturnTo,
    extractTokenFromUrl,
    type AuthProviderPublic,
    type OIDCConfig,
    type AuthErrorDetails,
    type InviteResult,
};

export enum Role {
    ADMIN = 0,
    CONTRIBUTOR = 1,
    READER = 2,
    EMPLOYEE = 3,
}

export function roleToString(role: Role | null | undefined): string {
    if (role === null || role === undefined) return '';
    switch (role) {
        case Role.ADMIN: return I18n.t('ROLE_ADMIN');
        case Role.CONTRIBUTOR: return I18n.t('ROLE_CONTRIBUTOR');
        case Role.READER: return I18n.t('ROLE_READER');
        case Role.EMPLOYEE: return I18n.t('ROLE_EMPLOYEE');
        default: return '';
    }
}

export class AuthManager extends BaseAuthManager<users.IUserProtoRow> {
    public onAuthenticated?: () => void;
    private localUser: users.IUserProtoRow | null = null;

    constructor(onError?: (msg?: string) => void) {
        super({
            storageKey: 'auth_token',
            loginPathPrefix: `${API_BASE_URL}/api/v1/auth`,
            authConfigUrl: AUTH_CONFIG_PATH,
            fetchUser: async (token: string) => {
                const headers: Record<string, string> = {};
                if (token) {
                    headers[HEADER_AUTHORIZATION] = getAuthBearerString(token);
                }
                const response = await fetch(API_USERS_ME_PATH, { headers });
                if (!response.ok) {
                    return null;
                }
                const buffer = await response.arrayBuffer();
                const decoded = users.UserProtoRow.decode(new Uint8Array(buffer));
                return users.UserProtoRow.toObject(decoded, { longs: String, objects: true }) as users.IUserProtoRow;
            },
            onError: (err) => {
                if (onError) onError(err);
            },
        });

        CacheSync.onInvalidate(async (payload) => {
            if (payload.domain === CACHE_DOMAIN_USERS || payload.domain === CACHE_DOMAIN_ALL) {
                await this.refreshCurrentUser();
            }
        });
    }

    private async fetchLocalUser(): Promise<users.IUserProtoRow | null> {
        try {
            const response = await fetch(API_USERS_ME_PATH);
            if (!response.ok) {
                return null;
            }
            const buffer = await response.arrayBuffer();
            const decoded = users.UserProtoRow.decode(new Uint8Array(buffer));
            this.localUser = users.UserProtoRow.toObject(decoded, { longs: String, objects: true }) as users.IUserProtoRow;
            return this.localUser;
        } catch {
            return null;
        }
    }

    public override async init(): Promise<void> {
        const caps = await loadCapabilities();
        if (caps.auth_required) {
            await super.init();
        }
    }

    public async getIdToken(): Promise<string | null> {
        if (!getCapabilities().auth_required) {
            return null;
        }
        return this.getAuthToken();
    }

    public async getAuthHeaders(): Promise<Record<string, string>> {
        const token = await this.getIdToken();
        return token ? { [HEADER_AUTHORIZATION]: getAuthBearerString(token) } : {};
    }

    public override getUser(): users.IUserProtoRow | null {
        if (!getCapabilities().auth_required) {
            return this.localUser;
        }
        return super.getUser();
    }

    public override async refreshCurrentUser(): Promise<users.IUserProtoRow | null> {
        if (!getCapabilities().auth_required) {
            return this.fetchLocalUser();
        }
        return super.refreshCurrentUser();
    }

    public override async establishSession(): Promise<boolean> {
        if (!getCapabilities().auth_required) {
            const user = await this.fetchLocalUser();
            const ok = user !== null;
            if (ok && this.onAuthenticated) {
                this.onAuthenticated();
            }
            return ok;
        }
        const ok = await super.establishSession();
        if (ok && this.onAuthenticated) {
            this.onAuthenticated();
        }
        return ok;
    }

    public getEmail(): string | null {
        return this.getUser()?.email || null;
    }

    public override getRole(companyId: string | number): Role | null {
        if (!getCapabilities().auth_required) {
            return this.localUser ? Role.ADMIN : null;
        }
        const rawRole = super.getRole(companyId);
        if (rawRole !== null && rawRole !== undefined) {
            return rawRole as number as Role;
        }
        return null;
    }
}

export class SignInPanelHandler extends BaseSignInPanelHandler {
    constructor(authManager?: AuthManager) {
        super(authManager, 'sign-in-panel', {
            buttonsContainerId: 'sign-in-buttons-container',
            singleLinkId: 'sign-in-link',
        });
    }
}
