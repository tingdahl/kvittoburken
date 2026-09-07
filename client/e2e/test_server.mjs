import http from 'node:http';
import fs from 'node:fs';
import path from 'node:path';
import zlib from 'node:zlib';
import { fileURLToPath } from 'node:url';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const publicDir = path.resolve(__dirname, '../public');

const MIME_TYPES = {
    '.html': 'text/html; charset=utf-8',
    '.css': 'text/css; charset=utf-8',
    '.js': 'application/javascript; charset=utf-8',
    '.mjs': 'application/javascript; charset=utf-8',
    '.json': 'application/json; charset=utf-8',
    '.svg': 'image/svg+xml',
    '.png': 'image/png',
    '.jpg': 'image/jpeg',
    '.ico': 'image/x-icon',
    '.wasm': 'application/wasm',
    '.map': 'application/json',
};

const server = http.createServer((req, res) => {
    // Enable CORS
    res.setHeader('Access-Control-Allow-Origin', '*');
    res.setHeader('Access-Control-Allow-Methods', 'GET, POST, PUT, DELETE, OPTIONS');
    res.setHeader('Access-Control-Allow-Headers', '*');

    if (req.method === 'OPTIONS') {
        res.writeHead(204);
        res.end();
        return;
    }

    const urlPath = req.url ? req.url.split('?')[0] : '/';
    let cleanPath = urlPath === '/' ? '/index.html' : urlPath;
    if (!path.extname(cleanPath)) {
        cleanPath = cleanPath + '.html';
    }

    let filePath = path.join(publicDir, cleanPath);
    if (!filePath.startsWith(publicDir)) {
        res.writeHead(403);
        res.end('Forbidden');
        return;
    }

    let serveFile = filePath;
    let isBr = false;

    if (fs.existsSync(filePath) && fs.statSync(filePath).isFile()) {
        serveFile = filePath;
    } else if (fs.existsSync(filePath + '.br') && fs.statSync(filePath + '.br').isFile()) {
        serveFile = filePath + '.br';
        isBr = true;
    } else {
        // Fallback to index.html for SPA
        filePath = path.join(publicDir, 'index.html');
        if (fs.existsSync(filePath)) {
            serveFile = filePath;
        } else if (fs.existsSync(filePath + '.br')) {
            serveFile = filePath + '.br';
            isBr = true;
        } else {
            res.writeHead(404);
            res.end('Not found');
            return;
        }
    }

    const ext = path.extname(cleanPath) || '.html';
    const contentType = MIME_TYPES[ext] || 'application/octet-stream';
    const acceptEncoding = req.headers['accept-encoding'] || '';

    try {
        const fileContent = fs.readFileSync(serveFile);
        if (isBr) {
            if (acceptEncoding.includes('br')) {
                res.writeHead(200, {
                    'Content-Type': contentType,
                    'Content-Encoding': 'br',
                    'Vary': 'Accept-Encoding',
                });
                res.end(fileContent);
            } else {
                const decompressed = zlib.brotliDecompressSync(fileContent);
                res.writeHead(200, {
                    'Content-Type': contentType,
                    'Content-Length': decompressed.length,
                    'Vary': 'Accept-Encoding',
                });
                res.end(decompressed);
            }
        } else {
            res.writeHead(200, {
                'Content-Type': contentType,
                'Content-Length': fileContent.length,
            });
            res.end(fileContent);
        }
    } catch (err) {
        res.writeHead(500);
        res.end('Error serving file: ' + err.message);
    }
});

const port = process.env.PORT || 8080;
server.listen(port, '127.0.0.1', () => {
    console.log(`Test server running at http://127.0.0.1:${port}`);
});
