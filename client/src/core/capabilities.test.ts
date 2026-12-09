import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { loadCapabilities, getCapabilities, setCapabilitiesForTest } from './capabilities.js';

describe('capabilities', () => {
    const originalFetch = globalThis.fetch;

    beforeEach(() => {
        setCapabilitiesForTest(null);
    });

    afterEach(() => {
        globalThis.fetch = originalFetch;
        setCapabilitiesForTest(null);
    });

    it('defaults to server multi-user mode', () => {
        expect(getCapabilities()).toEqual({
            mode: 'server',
            multi_user: true,
            auth_required: true,
            storage_configured: true,
            storage_management: false,
        });
    });

    it('parses local single-user capabilities from backend', async () => {
        globalThis.fetch = vi.fn().mockResolvedValue(
            new Response(
                JSON.stringify({
                    mode: 'local',
                    multi_user: false,
                    auth_required: false,
                    storage_configured: false,
                    storage_management: true,
                }),
                { status: 200, headers: { 'Content-Type': 'application/json' } }
            )
        ) as any;

        const caps = await loadCapabilities();
        expect(caps).toEqual({
            mode: 'local',
            multi_user: false,
            auth_required: false,
            storage_configured: false,
            storage_management: true,
        });
        expect(getCapabilities()).toEqual(caps);
    });

    it('falls back to server defaults when endpoint fails', async () => {
        globalThis.fetch = vi.fn().mockRejectedValue(new Error('network error')) as any;

        const caps = await loadCapabilities();
        expect(caps).toEqual({
            mode: 'server',
            multi_user: true,
            auth_required: true,
            storage_configured: true,
            storage_management: false,
        });
    });
});
