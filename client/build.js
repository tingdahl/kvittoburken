import esbuild from 'esbuild';

const assetsBaseUrl = (process.env.ASSETS_URL || process.env.ASSETS_BASE_URL || '').replace(/\/+$/, '');
const apiBaseUrl = (process.env.API_BASE_URL || '').replace(/\/+$/, '');

console.log(`Building frontend bundle (ASSETS_BASE_URL: "${assetsBaseUrl}", API_BASE_URL: "${apiBaseUrl}")...`);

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
    plugins: [noInquirePlugin],
    define: {
        __ASSETS_BASE_URL__: JSON.stringify(assetsBaseUrl),
        __API_BASE_URL__: JSON.stringify(apiBaseUrl),
    },
});

console.log('Frontend bundle built successfully.');
