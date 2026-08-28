import { User, UserManager, WebStorageStateStore } from "oidc-client-ts";
import { PanelHandler } from "./pagemanager.js";
import { users } from "../proto/compiled_proto.js";
import { I18n } from "./i18n.js";
import {
    getAuthBearerString,
    HEADER_AUTHORIZATION,
    HTTP_EVENT_CLICK,
    API_CONFIG_PATH,
    API_USERS_ME_PATH,
    API_AUTH_TOKEN_PATH,
} from "./common.js";
import { CacheSync, CACHE_DOMAIN_USERS, CACHE_DOMAIN_ALL } from "./cache_sync.js";

interface OIDCConfig {
    authority: string;
    client_id: string;
}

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

export class AuthManager {
    private userManager: UserManager | null;
    private onError: (msg?: string) => void;
    private currentUser: users.IUserProtoRow | null = null;
    public onAuthenticated?: () => void;

    constructor(onError: (msg?: string) => void) {
        this.userManager = null;
        this.onError = onError;

        CacheSync.onInvalidate(async (payload) => {
            if (payload.domain === CACHE_DOMAIN_USERS || payload.domain === CACHE_DOMAIN_ALL) {
                await this.refreshCurrentUser();
            }
        });
    }

    public async init() {

        const response: Response = await fetch(API_CONFIG_PATH);
        if (!response.ok)
            throw new Error("OIDC not configured on backend.");

        const config: OIDCConfig = await response.json();

        if (!config.authority || !config.client_id)
            throw new Error("OIDC not configured on backend.");

        const tokenEndpoint = API_AUTH_TOKEN_PATH.startsWith("http")
            ? API_AUTH_TOKEN_PATH
            : window.location.origin + API_AUTH_TOKEN_PATH;

        this.userManager = new UserManager({
            authority: config.authority,
            client_id: config.client_id,
            redirect_uri: window.location.origin + '/',
            post_logout_redirect_uri: window.location.origin + '/',
            response_type: 'code',
            scope: 'openid email profile',
            metadataSeed: {
                token_endpoint: tokenEndpoint,
            },
            userStore: new WebStorageStateStore({ store: window.localStorage }),
            stateStore: new WebStorageStateStore({ store: window.localStorage }),
            automaticSilentRenew: false,
        });

        this.userManager.events.addUserLoaded((user: User) => {
            console.log("User loaded:", user);
        });

        this.userManager.events.addSilentRenewError((error: Error) => {
            console.error("Silent renew error:", error);
            this.onError("Session renewal failed. Please sign in again.");
        });

        this.userManager.events.addUserSignedOut(() => {
            console.log("User signed out");
            this.currentUser = null;
            this.userManager?.removeUser();
        });
    }

    async signinCallback(): Promise<void> {
        try {
            await this.userManager?.signinCallback();
        } catch (err) {
            console.error("Sign-in callback failed:", err);
            this.onError("Login failed. Please try again.");
        }
    }

    async signout(): Promise<void> {
        try {
            await this.userManager?.signoutRedirect();
        } catch (err) {
            console.error("Sign-out failed:", err);
            this.onError("Logout failed. Please try again.");
        }
    }

    public async getUser(): Promise<User | null> {
        if (!this.userManager)
            return null;
        try {
            return await this.userManager.getUser();
        } catch (err) {
            console.error("Error getting user from storage:", err);
            return null;
        }
    }

    public async getIdToken(): Promise<string | null> {
        const user = await this.getUser();
        if (!user)
            return null;
        return user.id_token || null;
    }

    public async signinRedirect(): Promise<void> {
        try {
            await this.userManager?.signinRedirect();
        } catch (err) {
            console.error("Sign-in redirect failed:", err);
            this.onError("Login failed. Please try again.");
        }
    }

    async establishSession(): Promise<boolean> {
        // Process OIDC redirect callback if returning from identity provider (handles code/state search query params and hash fragments)
        if (
            window.location.search.includes("code=") ||
            window.location.search.includes("state=") ||
            window.location.hash.includes("id_token=") ||
            window.location.hash.includes("access_token=") ||
            window.location.hash.includes("state=")
        ) {
            try {
                await this.userManager?.signinCallback();
            } catch (err) {
                console.error("Error processing OIDC callback:", err);
            } finally {
                window.history.replaceState({}, document.title, window.location.pathname);
            }
        }

        // Check for existing session (from localStorage)
        const oidcUser = await this.getUser();
        if (!oidcUser || oidcUser.expired) {
            this.currentUser = null;
            return false;
        }

        // Fetch backend user profile
        this.currentUser = await this.fetchCurrentUser();
        if (this.currentUser && this.onAuthenticated) {
            this.onAuthenticated();
        }
        return this.currentUser !== null;
    }

    public async refreshCurrentUser(): Promise<users.IUserProtoRow | null> {
        this.currentUser = await this.fetchCurrentUser();
        return this.currentUser;
    }

    private async fetchCurrentUser(): Promise<users.IUserProtoRow | null> {
        try {
            const token = await this.getIdToken();
            const headers: Record<string, string> = {};
            if (token) {
                headers[HEADER_AUTHORIZATION] = getAuthBearerString(token);
            }

            const response = await fetch(API_USERS_ME_PATH, { headers });
            if (!response.ok) {
                console.error(`Failed to fetch current user: ${response.statusText}`);
                return null;
            }

            const buffer = await response.arrayBuffer();
            const payload = new Uint8Array(buffer);
            return users.UserProtoRow.decode(payload);
        } catch (err) {
            console.error("Error fetching current user:", err);
            return null;
        }
    }

    isAuthenticated(): boolean {
        return this.currentUser !== null;
    }

    getEmail(): string | null {
        return this.currentUser?.email || null;
    }

    getRole(companyId: string): Role | null {
        const roles = this.currentUser?.companyRoles;
        if (!roles) return null;

        // Check for site-wide admin role (key "1" = all companies)
        if (roles['1'] !== undefined) {
            return roles['1'] as number as Role;
        }

        if (roles[companyId] !== undefined) {
            return roles[companyId] as number as Role;
        }

        return null;
    }
}


export class SignInPanelHandler extends PanelHandler {
    private authManager?: AuthManager;

    constructor(authManager?: AuthManager) {
        super('sign-in-panel');
        this.authManager = authManager;
    }

    override async init(): Promise<void> {
        const signInLink = document.getElementById('sign-in-link');
        if (signInLink && this.authManager) {
            signInLink.onclick = (e) => {
                e.preventDefault();
                this.authManager?.signinRedirect();
            };
        }
    }
}
