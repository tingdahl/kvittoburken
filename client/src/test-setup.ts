import { vi } from 'vitest';

// Polyfill Map.prototype.getOrInsertComputed and getOrInsert for pdfjs-dist (TC39 stage 3)
if (typeof (Map.prototype as any).getOrInsertComputed === 'undefined') {
    (Map.prototype as any).getOrInsertComputed = function (key: any, callbackFn: (key: any) => any) {
        if (this.has(key)) {
            return this.get(key);
        }
        const value = callbackFn(key);
        this.set(key, value);
        return value;
    };
}
if (typeof (Map.prototype as any).getOrInsert === 'undefined') {
    (Map.prototype as any).getOrInsert = function (key: any, defaultValue: any) {
        if (this.has(key)) {
            return this.get(key);
        }
        this.set(key, defaultValue);
        return defaultValue;
    };
}

// Polyfill WeakMap.prototype.getOrInsertComputed and getOrInsert for pdfjs-dist v6.5+ (TC39 stage 4)
if (typeof (WeakMap.prototype as any).getOrInsertComputed === 'undefined') {
    (WeakMap.prototype as any).getOrInsertComputed = function (key: object, callbackFn: (key: object) => any) {
        if (this.has(key)) {
            return this.get(key);
        }
        const value = callbackFn(key);
        this.set(key, value);
        return value;
    };
}
if (typeof (WeakMap.prototype as any).getOrInsert === 'undefined') {
    (WeakMap.prototype as any).getOrInsert = function (key: object, defaultValue: any) {
        if (this.has(key)) {
            return this.get(key);
        }
        this.set(key, defaultValue);
        return defaultValue;
    };
}

// Polyfill Uint8Array.prototype.toHex for pdfjs-dist (TC39 stage 3/4)
if (typeof (Uint8Array.prototype as any).toHex === 'undefined') {
    (Uint8Array.prototype as any).toHex = function () {
        return Array.from(this).map(b => b.toString(16).padStart(2, '0')).join('');
    };
}

// Polyfill Promise.try for pdfjs-dist v6.3+ (TC39 stage 4)
if (typeof (Promise as any).try === 'undefined') {
    (Promise as any).try = function <T>(fn: (...args: any[]) => T | PromiseLike<T>, ...args: any[]): Promise<T> {
        return new Promise<T>((resolve) => resolve(fn(...args)));
    };
}

// Polyfill DOMMatrix and DOMPoint for JSDOM / pdfjs-dist in Node environment if missing
if (typeof globalThis.DOMMatrix === 'undefined') {
    class DOMMatrixMock {
        a = 1; b = 0; c = 0; d = 1; e = 0; f = 0;
        m11 = 1; m12 = 0; m21 = 0; m22 = 1; m41 = 0; m42 = 0;
        constructor(init?: string | number[]) {
            if (Array.isArray(init) && init.length >= 6) {
                this.a = init[0]; this.b = init[1];
                this.c = init[2]; this.d = init[3];
                this.e = init[4]; this.f = init[5];
            }
        }
        multiply(m: any) { return this; }
        translate(tx = 0, ty = 0) { return this; }
        scale(sx = 1, sy = sx) { return this; }
        transformPoint(p: any) { return p; }
    }
    (globalThis as any).DOMMatrix = DOMMatrixMock;
    (globalThis as any).DOMPoint = class { x = 0; y = 0; z = 0; w = 1; };
}

// Polyfill createImageBitmap for JSDOM
if (typeof globalThis.createImageBitmap === 'undefined') {
    (globalThis as any).createImageBitmap = async (source: any) => {
        const canvas = document.createElement('canvas');
        canvas.width = source.width || source.naturalWidth || 100;
        canvas.height = source.height || source.naturalHeight || 100;
        (canvas as any).close = () => {};
        return canvas;
    };
}

// Polyfill Path2D if missing
if (typeof (globalThis as any).Path2D === 'undefined') {
    (globalThis as any).Path2D = class {
        addPath() {}
        closePath() {}
        moveTo() {}
        lineTo() {}
        bezierCurveTo() {}
        quadraticCurveTo() {}
        arc() {}
        arcTo() {}
        ellipse() {}
        rect() {}
    };
}

// Polyfill canvas.toBlob in JSDOM
if (typeof HTMLCanvasElement !== 'undefined') {
    HTMLCanvasElement.prototype.toBlob = function (callback: (blob: Blob | null) => void, type = 'image/webp', quality = 0.8) {
        const isWebp = type.includes('webp');
        const bytes = isWebp
            ? new Uint8Array([0x52, 0x49, 0x46, 0x46, 0x20, 0x00, 0x00, 0x00, 0x57, 0x45, 0x42, 0x50])
            : new Uint8Array([0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46]);
        const blob = new Blob([bytes], { type });
        Promise.resolve().then(() => callback(blob));
    };
}
