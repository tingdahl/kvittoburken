import { UserManager, WebStorageStateStore, User } from "oidc-client-ts";
import { I18n } from "./i18n.js";

const signInPanelId: string = 'sign-in-panel';
const signInLinkKey: string = 'sign-in-link';

//Global variables
let userManager: UserManager | null = null;

// Setup initial load 
document.addEventListener("DOMContentLoaded", init);

class PanelHandler {
    id: string;
    el: HTMLElement | null;

    refresh(): void {
    }

    constructor(id: string) {
        this.id = id;
        this.el = document.getElementById(id);
    }

    async init(): Promise<void> {
        return Promise.resolve();
    }
}


class PanelManager {
    parentElement: HTMLElement | null;
    panels: PanelHandler[];

    constructor(parentElementId: string) {
        this.parentElement = document.getElementById(parentElementId);
        this.panels = [];
    }

    async init(): Promise<void[]> {
        const initPromise = this.panels.map(item => item.init())
        return Promise.all(initPromise);
    }

    addPanel(panel: PanelHandler): void {
        this.panels.push(panel);
    }

    showPanel(id: string): void {
        this.panels.forEach((panel) => {
            if (panel.id === id) {
                panel.refresh();
            }
        });

        for (const child of this.parentElement!.children) {
            const htmlChild: HTMLElement = child as HTMLElement;
            if (htmlChild.id === id) {
                htmlChild.style.display = 'block';
            } else {
                htmlChild.style.display = 'none';
            }
        }
    }
}

const panelManager = new PanelManager('main-content');

function showError(msg?: string): void {
    document.getElementById('loading-state')!.style.display = 'none';
    const el = document.getElementById('error-state')!
    if (msg) {
        const p = el.querySelector('p');
        if (p) p.textContent = msg;
    }
    el.style.display = 'block';
}

async function init(): Promise<void> {

    await I18n.load('sv'); // Default to Swedish as requested
    await panelManager.init();

    try {

        // Check for existing session
        if (!userManager) {
            throw new Error("User manager not initialized");
        }
        const user = await userManager.getUser();
        if (user && !user.expired) {
            // Already logged in — go straight to companies
            //window.location.replace('/companies');
            return;
        }

        // Not authenticated — show login button
        //showLogin();


    } catch (e) {
        console.error("Initialization failed:", e);
        showError();
    }
}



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

class SignInPanelHandler extends PanelHandler {
    constructor() {
        super('sign-in-panel');

    }
    async init(): Promise<void> {
        await super.init();
        const config = await this.fetchOIDCConfig();

        if (!config.authority || !config.client_id) {
            console.error("OIDC not configured on backend.", config);
            showError();
            return;
        }

        userManager = createUserManager(config);
        const signInLink: HTMLAnchorElement | null = document.getElementById(signInLinkKey) as HTMLAnchorElement;
        if (signInLink) {
            signInLink.addEventListener('click', async () => {
                try {
                    await userManager!.signinRedirect();
                } catch (err) {
                    console.error("Sign-in redirect failed:", err);
                    showError("Login failed. Please try again.");
                }
            });
        }
        else {
            console.error("Sign-in link not found:", signInLinkKey);
            showError("Login failed. Please try again.");
        }

    }

    async fetchOIDCConfig(): Promise<OIDCConfig> {
        const response = await fetch('/api/config');
        if (!response.ok) throw new Error("Failed to fetch OIDC config");
        return response.json();
    }
}

panelManager.addPanel(new SignInPanelHandler());
