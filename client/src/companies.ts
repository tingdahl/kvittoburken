import { UserManager, WebStorageStateStore } from "oidc-client-ts";
import { I18n } from './i18n.js';
import { companies, users } from "./compiled_proto.js";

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

function getRoleName(role: number): string {
    switch (role) {
        case 0: return I18n.t("ROLE_ADMIN");
        case 1: return I18n.t("ROLE_CONTRIBUTOR");
        case 2: return I18n.t("ROLE_READER");
        case 3: return I18n.t("ROLE_EMPLOYEE");
        default: return I18n.t("ROLE_UNKNOWN");
    }
}

function getTypeName(type: number): string {
    switch (type) {
        case 0: return I18n.t("TYPE_PRIVATE");
        case 1: return I18n.t("TYPE_INCORPORATED");
        default: return I18n.t("TYPE_UNKNOWN");
    }
}

function escapeHtml(str: string): string {
    const div = document.createElement('div');
    div.textContent = str;
    return div.innerHTML;
}

async function renderCompanies(token: string): Promise<void> {
    const listDiv = document.getElementById('company-list');
    if (!listDiv) return;

    listDiv.innerHTML = '<div class="spinner" style="margin: 2rem auto; width: 30px; height: 30px;"></div>';

    try {
        const [compResp, userResp] = await Promise.all([
            fetch('/api/companies', { headers: { 'Authorization': `Bearer ${token}` } }),
            fetch('/api/users/me', { headers: { 'Authorization': `Bearer ${token}` } })
        ]);

        if (!compResp.ok || !userResp.ok) {
            const compText = !compResp.ok ? await compResp.text() : '';
            const userText = !userResp.ok ? await userResp.text() : '';
            throw new Error(
                `API error — companies: ${compResp.status} ${compText}, users/me: ${userResp.status} ${userText}`
            );
        }

        const [compBuffer, userBuffer] = await Promise.all([
            compResp.arrayBuffer(),
            userResp.arrayBuffer()
        ]);

        const decodedComps = companies.CompaniesProto.decode(new Uint8Array(compBuffer));
        const decodedUser = users.UserProtoRow.decode(new Uint8Array(userBuffer));

        listDiv.innerHTML = '';

        if (!decodedComps.companies || decodedComps.companies.length === 0) {
            listDiv.innerHTML = `
                <div class="empty-state">
                    <div class="empty-icon">🏢</div>
                    <p class="empty-hint">${I18n.t("NO_COMPANIES_ASSIGNED")}</p>
                </div>`;
            return;
        }

        decodedComps.companies.forEach((c: any) => {
            const card = document.createElement('div');
            card.className = 'company-card';
            card.id = `company-${c.id}`;

            // Map the role from the decoded user's companyRoles map
            const roleInt: number = decodedUser.companyRoles[c.id];
            const roleName = getRoleName(roleInt);
            const typeLabel = getTypeName(c.companyType);

            const titleBlock = document.createElement('div');
            titleBlock.className = 'company-title-block';
            titleBlock.innerHTML = `
                <strong>${escapeHtml(c.name)}</strong>
                <span class="role-badge">${roleName}</span>`;

            const metaBlock = document.createElement('div');
            metaBlock.className = 'company-meta';

            const details: string[] = [];
            if (c.legalId) details.push(`${I18n.t("LEGAL_ID")}: ${escapeHtml(c.legalId)}`);
            details.push(`${I18n.t("TYPE")}: ${typeLabel}`);
            if (c.createdAtUnixMs) {
                const d = new Date(Number(c.createdAtUnixMs));
                details.push(`${I18n.t("CREATED")} ${d.toLocaleDateString()}`);
            }
            metaBlock.innerText = details.join(' · ');

            card.appendChild(titleBlock);
            card.appendChild(metaBlock);
            listDiv.appendChild(card);
        });
    } catch (err: any) {
        listDiv.innerHTML = `<p class="error-message">${I18n.t("FAILED_TO_LOAD_COMPANIES")}: ${escapeHtml(err.message)}</p>`;
        console.error(err);
    }
}

async function init(): Promise<void> {
    await I18n.load('sv'); // Default to Swedish

    try {
        const config = await fetchConfig();

        if (!config.authority || !config.client_id) {
            console.error("OIDC not configured. Redirecting to login.");
            window.location.href = '/';
            return;
        }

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

        // Check for existing OIDC session
        const user = await userManager.getUser();

        if (!user || user.expired) {
            // No valid session — redirect to login
            window.location.href = '/';
            return;
        }

        // Show the dashboard
        const dashContainer = document.getElementById('dashboard-container');
        if (dashContainer) dashContainer.style.display = 'block';

        const dashUser = document.getElementById('dashboard-user');
        if (dashUser) {
            const email = user.profile?.email || user.profile?.preferred_username || I18n.t("AUTHENTICATED");
            dashUser.innerText = `${I18n.t("VERIFIED_AS")} ${email}`;
        }

        // Render companies using the id_token
        await renderCompanies(user.id_token!);

        // Sign Out button
        document.getElementById('sign-out-btn')?.addEventListener('click', async () => {
            try {
                await userManager!.removeUser();
            } catch (e) {
                console.error("Sign out failed", e);
            }
            window.location.href = '/';
        });

        // Back Home button
        document.getElementById('home-btn')?.addEventListener('click', () => {
            window.location.href = '/';
        });

    } catch (e) {
        console.error("Init failed", e);
        const listDiv = document.getElementById('company-list');
        if (listDiv) {
            listDiv.innerHTML = `<p class="error-message">${I18n.t("FAILED_TO_INITIALIZE")}</p>`;
        }
    }
}

document.addEventListener("DOMContentLoaded", init);
