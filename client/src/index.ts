import { UserManager, WebStorageStateStore, User } from "oidc-client-ts";
import { I18n } from "./i18n.js";

interface OIDCConfig {
    authority: string;
    client_id: string;
    client_secret: string;
}

let userManager: UserManager | null = null;

async function fetchConfig(): Promise<OIDCConfig> {
    const response = await fetch('/api/config');
    if (!response.ok) throw new Error("Failed to fetch OIDC config");
    return response.json();
}

function showLogin(): void {
    document.getElementById('loading-state')!.style.display = 'none';
    document.getElementById('auth-buttons')!.style.display = 'block';
}

function showError(msg?: string): void {
    document.getElementById('loading-state')!.style.display = 'none';
    const el = document.getElementById('error-state')!;
    if (msg) {
        const p = el.querySelector('p');
        if (p) p.textContent = msg;
    }
    el.style.display = 'block';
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

async function init(): Promise<void> {
    await I18n.load('sv'); // Default to Swedish as requested

    try {
        const config = await fetchConfig();

        if (!config.authority || !config.client_id) {
            console.error("OIDC not configured on backend.", config);
            showError();
            return;
        }

        userManager = createUserManager(config);

        // Handle OIDC callback (redirect back from Google with ?code=...)
        if (window.location.search.includes('code=') && window.location.search.includes('state=')) {
            try {
                const user: User = await userManager.signinRedirectCallback();
                console.log("OIDC callback succeeded, user:", user?.profile?.email);
                // Clean URL and redirect to companies
                window.location.replace('/companies');
                return;
            } catch (cbErr) {
                console.error("OIDC callback processing failed:", cbErr);
                // Clean the URL so we don't retry the stale callback
                window.history.replaceState({}, '', '/');
                // Fall through to show login
            }
        }

        // Check for existing session
        const user = await userManager.getUser();
        if (user && !user.expired) {
            // Already logged in — go straight to companies
            window.location.replace('/companies');
            return;
        }

        // Not authenticated — show login button
        showLogin();

        // Bind login button
        document.getElementById('login-btn')?.addEventListener('click', async () => {
            try {
                await userManager!.signinRedirect();
            } catch (err) {
                console.error("Sign-in redirect failed:", err);
                alert("Login failed. Please try again.");
            }
        });

    } catch (e) {
        console.error("Initialization failed:", e);
        showError();
    }
}

document.addEventListener("DOMContentLoaded", init);
