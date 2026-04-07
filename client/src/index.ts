import { initializeApp } from "firebase/app";
import { getAuth, signInWithPopup, GoogleAuthProvider, OAuthProvider, User, onAuthStateChanged, signOut, Auth } from "firebase/auth";

async function fetchConfig() {
    const response = await fetch('/api/config');
    const config = await response.json();
    return config;
}

function showUI() {
    document.getElementById('loading-state')!.style.display = 'none';
    document.getElementById('auth-buttons')!.style.display = 'block';
}

async function buildDashboard(user: User, auth: Auth) {
    // Hide login
    document.getElementById('login-container')!.style.display = 'none';
    
    // Reveal Dashboard
    const dash = document.getElementById('dashboard-container')!;
    dash.style.display = 'block';
    document.getElementById('dashboard-user')!.innerText = `Verified as ${user.email}`;

    const token = await user.getIdToken();

    // Bind Add Company
    const addBtn = document.getElementById('add-company-btn');
    const inputField = document.getElementById('new-company-name') as HTMLInputElement;

    addBtn?.addEventListener('click', async () => {
        const name = inputField.value.trim();
        if (!name) return;

        addBtn.innerText = '...';
        try {
            const resp = await fetch('/api/companies', {
                method: 'POST',
                headers: {
                    'Authorization': `Bearer ${token}`,
                    'Content-Type': 'application/json'
                },
                body: JSON.stringify({ name })
            });

            if (resp.ok) {
                inputField.value = '';
                await fetchAndRenderCompanies(token);
            } else {
                alert("Creation failed: " + resp.statusText);
            }
        } catch(e) {
            alert(e);
        } finally {
            addBtn.innerText = 'Create';
        }
    });

    // Sign Out
    document.getElementById('sign-out-btn')?.addEventListener('click', async () => {
        await signOut(auth);
    });

    // Remove Account
    document.getElementById('remove-account-btn')?.addEventListener('click', async () => {
        const confirmDelete = confirm("Are you sure you want to request your account be removed? This scheduled deletion will happen in 60 seconds.");
        if (!confirmDelete) return;

        try {
            const resp = await fetch('/api/users/me', {
                method: 'DELETE',
                headers: { 'Authorization': `Bearer ${token}` }
            });
            if (resp.ok) {
                alert("Account marked for scheduled removal.");
                await signOut(auth);
            } else {
                alert("Error setting removal flag: " + resp.statusText);
            }
        } catch(e) {
            alert("Network error.");
        }
    });

    await fetchAndRenderCompanies(token);
}

async function fetchAndRenderCompanies(token: string) {
    const listDiv = document.getElementById('company-list')!;
    listDiv.innerHTML = '<div class="spinner" style="margin: 2rem auto; width: 30px; height: 30px;"></div>';

    try {
        const resp = await fetch('/api/companies', {
            method: 'GET',
            headers: { 'Authorization': `Bearer ${token}` }
        });
        
        if (!resp.ok) throw new Error("Fetch failed");
        
        const companies: any[] = await resp.json();
        listDiv.innerHTML = '';

        if (companies.length === 0) {
            listDiv.innerHTML = '<p style="color: #94a3b8; text-align: center; margin-top: 1rem;">No companies. Create one above!</p>';
            return;
        }

        companies.forEach(c => {
            const card = document.createElement('div');
            card.className = 'company-card';
            
            const titleBlock = document.createElement('div');
            titleBlock.className = 'company-title-block';
            titleBlock.innerText = c.name;

            const dateBlock = document.createElement('div');
            dateBlock.className = 'company-date';
            const d = new Date(c.created_at);
            dateBlock.innerText = `Created ${d.toLocaleDateString()}`;

            card.appendChild(titleBlock);
            card.appendChild(dateBlock);
            listDiv.appendChild(card);
        });
    } catch(err) {
        listDiv.innerHTML = `<p style="color: #ef4444; text-align: center;">Failed to load companies.</p>`;
    }
}

async function init() {
    try {
        const config = await fetchConfig();
        if (!config.projectId || !config.apiKey) {
            console.warn("Firebase not properly configured back-end. Running in dummy mode for testing.");
            showUI();
            return;
        }

        const app = initializeApp({
            apiKey: config.apiKey,
            authDomain: config.authDomain,
            projectId: config.projectId,
        });

        const auth = getAuth(app);

        // Native Routing Authentication Observer
        onAuthStateChanged(auth, user => {
            if (user) {
                if (window.location.pathname === '/') {
                    window.history.pushState(null, "", "/user");
                }
                buildDashboard(user, auth);
            } else {
                if (window.location.pathname === '/user') {
                    window.location.href = '/';
                } else {
                    showUI(); // On root, show login buttons
                }
                
                // Hide dashboard if visible
                document.getElementById('dashboard-container')!.style.display = 'none';
                document.getElementById('login-container')!.style.display = 'block';
            }
        });

        // UI Binding
        const googleBtn = document.getElementById('google-btn');
        const microsoftBtn = document.getElementById('microsoft-btn');

        googleBtn?.addEventListener('click', () => {
            const provider = new GoogleAuthProvider();
            signInWithPopup(auth, provider).catch(error => {
                console.error("Google login failed", error);
                alert("Login failed: " + error.message);
            });
        });

        microsoftBtn?.addEventListener('click', () => {
            const provider = new OAuthProvider('microsoft.com');
            provider.setCustomParameters({ tenant: 'common' });
            
            signInWithPopup(auth, provider).catch(error => {
                console.error("Microsoft login failed", error);
                alert("Login failed: " + error.message);
            });
        });

    } catch (e) {
        console.error("Initialization failed", e);
        document.getElementById('loading-state')!.innerHTML = `<p style="color: #ef4444;">Failed to connect.</p>`;
    }
}

// Start up the auth system
document.addEventListener("DOMContentLoaded", init);
