import { User, UserManager, WebStorageStateStore } from "oidc-client-ts";
import { PanelHandler } from "@tingdahl/tsutils/ui";
import { users } from "../proto/compiled_proto.js";
import { I18n } from "./i18n.js";
import {
    getAuthBearerString,
    HEADER_AUTHORIZATION,
    API_CONFIG_PATH,
    API_USERS_ME_PATH,
    API_AUTH_TOKEN_PATH,
} from "./common.js";
import { CacheSync, CACHE_DOMAIN_USERS, CACHE_DOMAIN_ALL } from "./cache_sync.js";

export const GOOGLE_SVG_ICON = `<svg class="sso-icon" width="18" height="18" viewBox="0 0 18 18" xmlns="http://www.w3.org/2000/svg"><path d="M17.64 9.2c0-.637-.057-1.251-.164-1.84H9v3.481h4.844c-.209 1.125-.843 2.078-1.796 2.717v2.258h2.908c1.702-1.567 2.684-3.874 2.684-6.616z" fill="#4285F4"/><path d="M9 18c2.43 0 4.467-.806 5.956-2.184l-2.908-2.258c-.806.54-1.837.86-3.048.86-2.344 0-4.328-1.584-5.036-3.711H.957v2.332A8.997 8.997 0 0 0 9 18z" fill="#34A853"/><path d="M3.964 10.707c-.18-.54-.282-1.117-.282-1.707 0-.59.102-1.167.282-1.707V4.961H.957A8.996 8.996 0 0 0 0 9c0 1.452.348 2.827.957 4.039l3.007-2.332z" fill="#FBBC05"/><path d="M9 3.58c1.321 0 2.508.454 3.44 1.345l2.582-2.58C13.463.891 11.426 0 9 0A8.997 8.997 0 0 0 .957 4.961L3.964 7.293C4.672 5.166 6.656 3.58 9 3.58z" fill="#EA4335"/></svg>`;

export const MICROSOFT_SVG_ICON = `<svg class="sso-icon" width="18" height="18" viewBox="0 0 21 21" xmlns="http://www.w3.org/2000/svg"><rect x="1" y="1" width="9" height="9" fill="#f25022"/><rect x="11" y="1" width="9" height="9" fill="#7fba00"/><rect x="1" y="11" width="9" height="9" fill="#00a4ef"/><rect x="11" y="11" width="9" height="9" fill="#ffb900"/></svg>`;

export const SSO_GENERIC_SVG_ICON = `<svg class="sso-icon" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/></svg>`;

export function getProviderIconSVG(iconName?: string, providerId?: string): string {
    const key = (iconName || providerId || '').toLowerCase();
    if (key.includes('google')) return GOOGLE_SVG_ICON;
    if (key.includes('microsoft') || key.includes('azure') || key.includes('entra')) return MICROSOFT_SVG_ICON;
    return SSO_GENERIC_SVG_ICON;
}

export interface AuthProviderPublic {
    id: string;
    name: string;
    icon?: string;
    authority: string;
    client_id: string;
    redirect_path?: string;
}

export interface OIDCConfig {
    auth_providers: AuthProviderPublic[];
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
    private userManagers: Map<string, UserManager> = new Map();
    private defaultUserManager: UserManager | null = null;
    private authProviders: AuthProviderPublic[] = [];
    private onError: (msg?: string) => void;
    private currentUser: users.IUserProtoRow | null = null;
    public onAuthenticated?: () => void;

    constructor(onError: (msg?: string) => void) {
        this.onError = onError;

        CacheSync.onInvalidate(async (payload) => {
            if (payload.domain === CACHE_DOMAIN_USERS || payload.domain === CACHE_DOMAIN_ALL) {
                await this.refreshCurrentUser();
            }
        });
    }

    public getProviders(): AuthProviderPublic[] {
        return this.authProviders;
    }

    public async init() {
        const response: Response = await fetch(API_CONFIG_PATH);
        if (!response.ok)
            throw new Error("OIDC not configured on backend.");

        const config: OIDCConfig = await response.json();
        this.authProviders = config.auth_providers || [];

        if (this.authProviders.length === 0)
            throw new Error("No auth providers configured on backend.");

        const tokenEndpoint = API_AUTH_TOKEN_PATH.startsWith("http")
            ? API_AUTH_TOKEN_PATH
            : window.location.origin + API_AUTH_TOKEN_PATH;

        for (const provider of this.authProviders) {
            const redirectUri = window.location.origin + (provider.redirect_path || '/');
            const manager = new UserManager({
                authority: provider.authority,
                client_id: provider.client_id,
                redirect_uri: redirectUri,
                post_logout_redirect_uri: window.location.origin + '/',
                response_type: 'code',
                scope: 'openid email profile',
                metadataSeed: {
                    token_endpoint: tokenEndpoint,
                },
                extraQueryParams: {
                    provider_id: provider.id,
                },
                userStore: new WebStorageStateStore({ store: window.localStorage }),
                stateStore: new WebStorageStateStore({ store: window.localStorage }),
                automaticSilentRenew: false,
            });

            manager.events.addUserLoaded((user: User) => {
                console.log(`User loaded from provider ${provider.id}:`, user);
            });

            manager.events.addSilentRenewError((error: Error) => {
                console.error("Silent renew error:", error);
                this.onError("Session renewal failed. Please sign in again.");
            });

            manager.events.addUserSignedOut(() => {
                console.log(`User signed out from provider ${provider.id}`);
                this.currentUser = null;
                manager.removeUser();
            });

            this.userManagers.set(provider.id, manager);
            if (!this.defaultUserManager) {
                this.defaultUserManager = manager;
            }
        }
    }

    public async signinRedirect(providerId?: string): Promise<void> {
        try {
            let manager: UserManager | undefined;
            if (providerId) {
                manager = this.userManagers.get(providerId);
            }
            if (!manager) {
                manager = this.defaultUserManager || undefined;
            }
            if (!manager) {
                throw new Error("No authentication provider available");
            }
            await manager.signinRedirect();
        } catch (err) {
            console.error("Sign-in redirect failed:", err);
            this.onError("Login failed. Please try again.");
        }
    }

    public async signout(): Promise<void> {
        try {
            for (const manager of this.userManagers.values()) {
                await manager.signoutRedirect();
            }
        } catch (err) {
            console.error("Sign-out failed:", err);
            this.onError("Logout failed. Please try again.");
        }
    }

    public async getUser(): Promise<User | null> {
        for (const manager of this.userManagers.values()) {
            try {
                const user = await manager.getUser();
                if (user && !user.expired) {
                    return user;
                }
            } catch (err) {
                console.error("Error getting user from manager:", err);
            }
        }
        return null;
    }

    public async getIdToken(): Promise<string | null> {
        const user = await this.getUser();
        if (!user)
            return null;
        return user.id_token || null;
    }

    async establishSession(): Promise<boolean> {
        // Process OIDC redirect callback if returning from identity provider
        if (
            window.location.search.includes("code=") ||
            window.location.search.includes("state=") ||
            window.location.hash.includes("id_token=") ||
            window.location.hash.includes("access_token=") ||
            window.location.hash.includes("state=")
        ) {
            let processed = false;
            for (const manager of this.userManagers.values()) {
                try {
                    await manager.signinCallback();
                    processed = true;
                    break;
                } catch (err) {
                    // Try next manager if state doesn't match this one
                }
            }
            if (processed) {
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
        this.renderButtons();
    }

    public renderButtons(): void {
        const container = document.getElementById('sign-in-buttons-container') || document.getElementById('sign-in-panel');
        if (!container || !this.authManager) return;

        const providers = this.authManager.getProviders();
        if (providers.length === 0) {
            const singleLink = document.getElementById('sign-in-link');
            if (singleLink) {
                singleLink.onclick = (e) => {
                    e.preventDefault();
                    this.authManager?.signinRedirect();
                };
            }
            return;
        }

        // Render multi-provider SSO buttons
        const buttonContainer = document.getElementById('sign-in-buttons-container');
        if (buttonContainer) {
            buttonContainer.innerHTML = '';
            for (const provider of providers) {
                const btn = document.createElement('button');
                btn.className = 'sso-sign-in-btn';
                btn.type = 'button';
                btn.innerHTML = getProviderIconSVG(provider.icon, provider.id);
                const nameSpan = document.createElement('span');
                nameSpan.textContent = provider.name;
                btn.appendChild(document.createTextNode(' '));
                btn.appendChild(nameSpan);
                btn.onclick = (e) => {
                    e.preventDefault();
                    this.authManager?.signinRedirect(provider.id);
                };
                buttonContainer.appendChild(btn);
            }
        }
    }
}
