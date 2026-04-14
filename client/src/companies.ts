import { initializeApp } from "firebase/app";
import { getAuth, onAuthStateChanged, signOut } from "firebase/auth";
import { companies, users } from "../public/compiled_proto.js";

async function fetchConfig(): Promise<any> {
    const response = await fetch('/api/config');
    const config = await response.json();
    return config;
}

function roleToStr(roleInt: number): string {
    if (roleInt === 0) return "Admin";
    if (roleInt === 1) return "Contributor";
    if (roleInt === 2) return "Reader";
    if (roleInt === 3) return "Employee";
    return "Unknown Role";
}

async function renderCompanies(token: string) {
    const listDiv = document.getElementById('company-list');
    if (!listDiv) return;
    try {
        const [compResp, userResp] = await Promise.all([
            fetch('/api/companies', { headers: { 'Authorization': `Bearer ${token}` } }),
            fetch('/api/users/me', { headers: { 'Authorization': `Bearer ${token}` } })
        ]);
        
        if (!compResp.ok || !userResp.ok) throw new Error("Fetch failed for companies or user data.");
        
        const [compBuffer, userBuffer] = await Promise.all([
            compResp.arrayBuffer(),
            userResp.arrayBuffer()
        ]);
        
        const decodedComps = companies.CompaniesProto.decode(new Uint8Array(compBuffer));
        const decodedUser = users.UserProtoRow.decode(new Uint8Array(userBuffer));
        
        listDiv.innerHTML = '';
        if (!decodedComps.companies || decodedComps.companies.length === 0) {
            listDiv.innerHTML = '<p style="color: #94a3b8; text-align: center; margin-top: 1rem;">No companies available.</p>';
            return;
        }
        
        decodedComps.companies.forEach((c: any) => {
            const card = document.createElement('div');
            card.className = 'company-card';
            
            const titleBlock = document.createElement('div');
            titleBlock.className = 'company-title-block';
            
            // Map the role dynamically from the decoded user state natively
            const roleInt = decodedUser.companyRoles[c.id];
            
            // Format styling injecting raw role strings decoded via helper
            titleBlock.innerHTML = `<strong>${c.name}</strong> <span style="font-size: 0.8rem; color: #a1a1aa; margin-left: 0.5rem;">[${roleToStr(roleInt)}]</span>`;
            
            const dateBlock = document.createElement('div');
            dateBlock.className = 'company-date';
            
            const d = new Date(Number(c.createdAtUnixMs));
            dateBlock.innerText = `Legal ID: ${c.legalId} | Created ${d.toLocaleDateString()}`;
            
            card.appendChild(titleBlock);
            card.appendChild(dateBlock);
            listDiv.appendChild(card);
        });
        
    } catch (err: any) {
        listDiv.innerHTML = `<p style="color: #ef4444; text-align: center;">Failed to load companies: ${err.message}</p>`;
        console.error(err);
    }
}

async function init() {
    try {
        const config = await fetchConfig();
        if (!config.projectId || !config.apiKey) {
            console.warn("Firebase not configured properly. Rendering static.");
            return;
        }

        const app = initializeApp({
            apiKey: config.apiKey,
            authDomain: config.authDomain,
            projectId: config.projectId,
        });

        const auth = getAuth(app);

        onAuthStateChanged(auth, user => {
            if (user) {
                const dashC = document.getElementById('dashboard-container');
                if (dashC) dashC.style.display = 'block';
                const dashU = document.getElementById('dashboard-user');
                if (dashU) dashU.innerText = `Verified as ${user.email}`;
                user.getIdToken().then((token: string) => renderCompanies(token));
            } else {
                window.location.href = '/';
            }
        });

        document.getElementById('sign-out-btn')?.addEventListener('click', async () => {
            await signOut(auth);
            window.location.href = '/'; // kick to sign-in securely
        });

        document.getElementById('home-btn')?.addEventListener('click', () => {
             window.location.href = '/';
        });
    } catch (e) {
        console.error("Init failed", e);
    }
}

document.addEventListener("DOMContentLoaded", init);
