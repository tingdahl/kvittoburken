import { UserManager, WebStorageStateStore } from "oidc-client-ts";
import { PanelHandler } from "./pagemanager.js";

interface OIDCConfig {
    authority: string;
    client_id: string;
    client_secret: string;
}

function createUserManager(config: OIDCConfig): UserManager {
    return new UserManager({
        authority: config.authority,
        client_id: config.client_id,
        redirect_uri: window.location.origin + '/',
        post_logout_redirect_uri: window.location.origin + '/',
        response_type: 'code',
        scope: 'openid email profile',
        client_secret: config.client_secret,
        userStore: new WebStorageStateStore({ store: window.localStorage }),
        stateStore: new WebStorageStateStore({ store: window.localStorage }),
        automaticSilentRenew: true,
    });
}

export class SignInPanelHandler extends PanelHandler {
    private setUserManager: (um: UserManager) => void;
    private onError: (msg?: string) => void;

    constructor(setUserManager: (um: UserManager) => void, onError: (msg?: string) => void) {
        super('sign-in-panel');
        this.setUserManager = setUserManager;
        this.onError = onError;
    }

    async init(): Promise<void> {
        await super.init();
        const config = await this.fetchOIDCConfig();

        if (!config.authority || !config.client_id) {
            console.error("OIDC not configured on backend.", config);
            this.onError();
            return;
        }

        const um = createUserManager(config);
        this.setUserManager(um);

        const signInLink: HTMLAnchorElement | null = document.getElementById('sign-in-link') as HTMLAnchorElement;
        if (signInLink) {
            signInLink.addEventListener('click', async () => {
                try {
                    await um.signinRedirect();
                } catch (err) {
                    console.error("Sign-in redirect failed:", err);
                    this.onError("Login failed. Please try again.");
                }
            });
        }
        else {
            console.error("Sign-in link not found: sign-in-link");
            this.onError("Login failed. Please try again.");
        }
    }

    async fetchOIDCConfig(): Promise<OIDCConfig> {
        const response = await fetch('/api/config');
        if (!response.ok) throw new Error("Failed to fetch OIDC config");
        return response.json();
    }
}
