import esbuild from 'esbuild';
import fs from 'node:fs';
import path from 'node:path';

const assetsBaseUrl = (process.env.ASSETS_URL || process.env.ASSETS_BASE_URL || '').replace(/\/+$/, '');
const apiBaseUrl = (process.env.API_BASE_URL || '').replace(/\/+$/, '');

console.log(`Building frontend bundle (ASSETS_BASE_URL: "${assetsBaseUrl}", API_BASE_URL: "${apiBaseUrl}")...`);

// Generate static public auth configuration from oidc-config.json at build time
function generatePublicAuthConfig() {
    const candidates = [
        path.resolve('../oidc-config.json'),
        path.resolve('oidc-config.json'),
        path.resolve('../oidc-config.template.json'),
        path.resolve('oidc-config.template.json'),
    ];
    let configRaw = process.env.OIDC_PROVIDERS_CONFIG || '';
    let sourcePath = 'OIDC_PROVIDERS_CONFIG env';
    if (!configRaw) {
        for (const p of candidates) {
            if (fs.existsSync(p)) {
                configRaw = fs.readFileSync(p, 'utf-8');
                sourcePath = p;
                break;
            }
        }
    }

    let providers = [];
    if (configRaw) {
        try {
            const parsed = JSON.parse(configRaw);
            const rawList = parsed.auth_providers || [];
            providers = rawList.map(p => ({
                id: p.id,
                name: p.name,
                icon: p.icon || p.id,
                authority: p.issuer || p.authority,
                ...(p.auth_url ? { auth_url: p.auth_url } : {}),
                ...(p.token_url ? { token_url: p.token_url } : {}),
                ...(p.jwks_url ? { jwks_url: p.jwks_url } : {}),
                ...(p.client_id ? { client_id: p.client_id } : {}),
                ...(p.client_id_name ? { client_id_name: p.client_id_name } : {}),
                redirect_path: p.redirect_path || `/api/v1/auth/callback/${p.id}`,
            }));
            console.log(`Extracted ${providers.length} public auth providers from ${sourcePath} -> public/auth-config.json`);
        } catch (e) {
            console.warn('Warning: failed to parse OIDC config during build:', e);
        }
    }

    fs.mkdirSync('public', { recursive: true });
    fs.writeFileSync('public/auth-config.json', JSON.stringify({ auth_providers: providers }, null, 2));
}

generatePublicAuthConfig();

const noInquirePlugin = {
    name: 'no-inquire',
    setup(build) {
        build.onResolve({ filter: /@protobufjs\/inquire/ }, args => ({
            path: args.path,
            namespace: 'no-inquire-ns',
        }));
        build.onLoad({ filter: /.*/, namespace: 'no-inquire-ns' }, () => ({
            contents: 'module.exports = function inquire() { return null; };',
            loader: 'js',
        }));
    },
};

const extensionEntry = process.env.EXTENSION_ENTRY
    ? path.resolve(process.env.EXTENSION_ENTRY)
    : path.resolve('src/core/extension_noop.ts');

const extensionPlugin = {
    name: 'app-extension',
    setup(build) {
        build.onResolve({ filter: /^@app-extension$/ }, () => ({
            path: extensionEntry,
        }));
    },
};

await esbuild.build({
    entryPoints: ['src/index.ts', 'src/viewfile.ts'],
    bundle: true,
    splitting: true,
    format: 'esm',
    target: 'es2022',
    outdir: 'public',
    publicPath: assetsBaseUrl ? `${assetsBaseUrl}/` : '/',
    treeShaking: true,
    sourcemap: true,
    plugins: [noInquirePlugin, extensionPlugin],
    define: {
        __ASSETS_BASE_URL__: JSON.stringify(assetsBaseUrl),
        __API_BASE_URL__: JSON.stringify(apiBaseUrl),
    },
});

console.log('Frontend bundle built successfully.');
