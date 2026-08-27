import { User, UserManager, WebStorageStateStore } from "oidc-client-ts";
import { PanelHandler } from "./pagemanager.js";
import { users } from "../proto/compiled_proto.js";
import { I18n } from "./i18n.js";
import { getAuthBearerString, HEADER_AUTHORIZATION, HTTP_EVENT_CLICK } from "./common.js";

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

export function roleToString(role: Role): string {
    switch (role) {
        case Role.ADMIN: return I18n.t('ROLE_ADMIN');
        case Role.CONTRIBUTOR: return I18n.t('ROLE_CONTRIBUTOR');
        case Role.READER: return I18n.t('ROLE_READER');
        case Role.EMPLOYEE: return I18n.t('ROLE_EMPLOYEE');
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
    }

    public async init() {

        const response: Response = await fetch('/api/v1/config');
        if (!response.ok)
            throw new Error("OIDC not configured on backend.");

        const config: OIDCConfig = await response.json();

        if (!config.authority || !config.client_id)
            throw new Error("OIDC not configured on backend.");

        this.userManager = new UserManager({
            authority: config.authority,
            client_id: config.client_id,
            redirect_uri: window.location.origin + '/',
            post_logout_redirect_uri: window.location.origin + '/',
            response_type: 'code',
            scope: 'openid email profile',
            metadataSeed: {
                token_endpoint: window.location.origin + '/api/v1/auth/token',
            },
            userStore: new WebStorageStateStore({ store: window.localStorage }),
            stateStore: new WebStorageStateStore({ store: window.localStorage }),
            automaticSilentRenew: false,
        });

        const signInLink: HTMLAnchorElement | null = document.getElementById('sign-in-link') as HTMLAnchorElement;
        if (signInLink) {
            signInLink.addEventListener(HTTP_EVENT_CLICK, (e) => {
                e.preventDefault();
                this.signinRedirect();
            });
        }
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

    async getUser(): Promise<User | null> {
        if (!this.userManager)
            return null;
        return await this.userManager.getUser();
    }

    async getIdToken(): Promise<string | null> {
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
        // Process OIDC redirect callback if returning from identity provider (handles both code query params and token hash fragments)
        if (
            (window.location.search.includes("code=") && window.location.search.includes("state=")) ||
            (window.location.hash.includes("id_token=") || window.location.hash.includes("access_token=") || window.location.hash.includes("state="))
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

    private async fetchCurrentUser(): Promise<users.IUserProtoRow | null> {
        try {
            const token = await this.getIdToken();
            const headers: Record<string, string> = {};
            if (token) {
                headers[HEADER_AUTHORIZATION] = getAuthBearerString(token);
            }

            const response = await fetch('/api/v1/users/me', { headers });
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
