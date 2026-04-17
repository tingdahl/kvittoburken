import { UserManager, WebStorageStateStore } from "oidc-client-ts";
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

function roleToStr(roleInt: number): string {
    switch (roleInt) {
        case 0: return "Admin";
        case 1: return "Contributor";
        case 2: return "Reader";
        case 3: return "Employee";
        default: return "Unknown Role";
    }
}

function companyTypeToStr(typeInt: number): string {
    switch (typeInt) {
        case 0: return "Private";
        case 1: return "Incorporated";
        default: return "Unknown";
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
                    <p>No companies available.</p>
                    <p class="empty-hint">You haven't been assigned to any companies yet.</p>
                </div>`;
            return;
        }

        decodedComps.companies.forEach((c: any) => {
            const card = document.createElement('div');
            card.className = 'company-card';
            card.id = `company-${c.id}`;

            // Map the role from the decoded user's companyRoles map
            const roleInt: number = decodedUser.companyRoles[c.id];
            const roleName = roleToStr(roleInt);
            const typeLabel = companyTypeToStr(c.companyType);

            const titleBlock = document.createElement('div');
            titleBlock.className = 'company-title-block';
            titleBlock.innerHTML = `
                <strong>${escapeHtml(c.name)}</strong>
                <span class="role-badge">${roleName}</span>`;

            const metaBlock = document.createElement('div');
            metaBlock.className = 'company-meta';

            const details: string[] = [];
            if (c.legalId) details.push(`Legal ID: ${escapeHtml(c.legalId)}`);
            details.push(`Type: ${typeLabel}`);
            if (c.createdAtUnixMs) {
                const d = new Date(Number(c.createdAtUnixMs));
                details.push(`Created ${d.toLocaleDateString()}`);
            }
            metaBlock.innerText = details.join(' · ');

            card.appendChild(titleBlock);
            card.appendChild(metaBlock);
            listDiv.appendChild(card);
        });
    } catch (err: any) {
        listDiv.innerHTML = `<p class="error-message">Failed to load companies: ${escapeHtml(err.message)}</p>`;
        console.error(err);
    }
}

async function init(): Promise<void> {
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
            const email = user.profile?.email || user.profile?.preferred_username || 'Authenticated';
            dashUser.innerText = `Verified as ${email}`;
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
            listDiv.innerHTML = `<p class="error-message">Failed to initialize. Please try again.</p>`;
        }
    }
}

document.addEventListener("DOMContentLoaded", init);
