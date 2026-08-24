/**
 * Client-side thumbnail generation utilities using Canvas
 */

export async function generateMicroThumbnail(file: File, maxDimension: number = 128): Promise<Uint8Array | null> {
    if (!file.type.startsWith('image/')) {
        return null;
    }

    try {
        let bitmap: ImageBitmap;
        if ('createImageBitmap' in window) {
            bitmap = await createImageBitmap(file);
        } else {
            bitmap = await new Promise<ImageBitmap>((resolve, reject) => {
                const img = new Image();
                img.onload = async () => {
                    resolve(await createImageBitmap(img));
                };
                img.onerror = reject;
                img.src = URL.createObjectURL(file);
            });
        }

        let width = bitmap.width;
        let height = bitmap.height;

        if (width > maxDimension || height > maxDimension) {
            if (width > height) {
                height = Math.round((height * maxDimension) / width);
                width = maxDimension;
            } else {
                width = Math.round((width * maxDimension) / height);
                height = maxDimension;
            }
        }

        const canvas = document.createElement('canvas');
        canvas.width = Math.max(width, 1);
        canvas.height = Math.max(height, 1);

        const ctx = canvas.getContext('2d');
        if (!ctx) return null;

        ctx.drawImage(bitmap, 0, 0, width, height);

        const blob = await new Promise<Blob | null>((resolve) => {
            // Prefer WebP, fallback to JPEG
            canvas.toBlob((b) => {
                if (b) resolve(b);
                else canvas.toBlob(resolve, 'image/jpeg', 0.8);
            }, 'image/webp', 0.8);
        });

        if (!blob) return null;

        const arrayBuffer = await blob.arrayBuffer();
        return new Uint8Array(arrayBuffer);
    } catch (e) {
        console.warn("Failed to generate micro-thumbnail:", e);
        return null;
    }
}

export function thumbnailToDataUrl(thumbnailBytes: Uint8Array | number[] | null | undefined): string | null {
    if (!thumbnailBytes || thumbnailBytes.length === 0) {
        return null;
    }

    const uint8 = thumbnailBytes instanceof Uint8Array ? thumbnailBytes : new Uint8Array(thumbnailBytes);
    let binary = '';
    const len = uint8.byteLength;
    for (let i = 0; i < len; i++) {
        binary += String.fromCharCode(uint8[i]);
    }
    const base64 = btoa(binary);

    // Detect WebP or JPEG header
    if (uint8[0] === 0x52 && uint8[1] === 0x49 && uint8[2] === 0x46 && uint8[3] === 0x46) {
        return `data:image/webp;base64,${base64}`;
    }
    return `data:image/jpeg;base64,${base64}`;
}
