import { UserManager, WebStorageStateStore } from "oidc-client-ts";
import { I18n } from './i18n.js';
import { companies } from "./compiled_proto.js";

interface OIDCConfig {
    authority: string;
    client_id: string;
    client_secret: string;
}

let userManager: UserManager | null = null;
let currentCompanyId: string | null = null;

async function fetchConfig(): Promise<OIDCConfig> {
    const response = await fetch('/api/config');
    if (!response.ok) throw new Error("Failed to fetch OIDC config");
    return response.json();
}

function getTypeName(type: number): string {
    switch (type) {
        case 0: return I18n.t("TYPE_PRIVATE");
        case 1: return I18n.t("TYPE_INCORPORATED");
        default: return I18n.t("TYPE_UNKNOWN");
    }
}

async function loadCompany(token: string, id: string): Promise<void> {
    const nameBreadcrumb = document.getElementById('company-name-breadcrumb');
    const nameHeader = document.getElementById('company-name-header');
    const metaHeader = document.getElementById('company-meta');
    const contentBody = document.getElementById('section-content');

    try {
        const response = await fetch(`/api/companies/${id}`, {
            headers: { 'Authorization': `Bearer ${token}` }
        });

        if (!response.ok) throw new Error(`API error: ${response.status}`);

        const buffer = await response.arrayBuffer();
        if (!buffer || buffer.byteLength === 0) throw new Error("Empty response from server");

        const comp = companies.CompanyProtoRow.decode(new Uint8Array(buffer));

        if (nameBreadcrumb) nameBreadcrumb.textContent = comp.name || null;
        if (nameHeader) nameHeader.textContent = comp.name || null;
        
        const details: string[] = [];
        if (comp.legalId) details.push(`${I18n.t("LEGAL_ID")}: ${comp.legalId}`);
        details.push(`${I18n.t("TYPE")}: ${getTypeName(comp.companyType || 0)}`);
        if (metaHeader) metaHeader.textContent = details.join(' · ');

        // Initial content for Overview
        if (contentBody) contentBody.innerHTML = `<p>Welcome to the overview for <strong>${comp.name}</strong>.</p>`;

    } catch (err: any) {
        console.error(err);
        if (contentBody) contentBody.innerHTML = `<p class="error-message">Failed to load company details: ${err.message}</p>`;
    }
}

async function init(): Promise<void> {
    await I18n.load('sv');

    const params = new URLSearchParams(window.location.search);
    const idParam = params.get('id');
    if (!idParam) {
        window.location.href = '/companies.html';
        return;
    }
    currentCompanyId = idParam;

    try {
        const config = await fetchConfig();

        userManager = new UserManager({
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

        const user = await userManager.getUser();
        if (!user || user.expired) {
            window.location.href = '/';
            return;
        }

        // Set user info
        const userEmail = document.getElementById('user-email');
        const userInitial = document.getElementById('user-initial');
        if (userEmail) userEmail.textContent = user.profile.email || 'User';
        if (userInitial) userInitial.textContent = (user.profile.email || 'U')[0].toUpperCase();

        await loadCompany(user.id_token!, currentCompanyId);

        // Sidebar Navigation
        document.querySelectorAll('.menu-item').forEach(item => {
            item.addEventListener('click', (e) => {
                document.querySelectorAll('.menu-item').forEach(mi => mi.classList.remove('active'));
                const target = e.currentTarget as HTMLElement;
                target.classList.add('active');
                
                const section = target.getAttribute('data-section');
                const contentBody = document.getElementById('section-content');
                if (contentBody) {
                    contentBody.innerHTML = `<h3>${section?.toUpperCase()}</h3><p>Content for ${section} will be implemented soon.</p>`;
                }
            });
        });

        // Back button
        document.getElementById('back-btn')?.addEventListener('click', () => {
            window.location.href = '/companies.html';
        });

        // Show the app and hide loading screen
        const loadingScreen = document.getElementById('loading-screen');
        const mainApp = document.getElementById('main-app');
        if (loadingScreen) loadingScreen.classList.add('hidden');
        if (mainApp) mainApp.style.opacity = '1';

    } catch (e) {
        console.error("Init failed", e);
        const loadingScreen = document.getElementById('loading-screen');
        if (loadingScreen) loadingScreen.innerHTML = '<p class="error-message">Initialization failed. Please refresh.</p>';
    }
}

document.addEventListener("DOMContentLoaded", init);
