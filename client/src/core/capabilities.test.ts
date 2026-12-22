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
            skattekonto_enabled: false,
        });
    });

    it('parses local single-user capabilities from backend', async () => {
        globalThis.fetch = vi.fn().mockResolvedValue(
            new Response(
                JSON.stringify({
                    mode: 'local',
                    multi_user: false,
                    auth_required: false,
                    skattekonto_enabled: false,
                }),
                { status: 200, headers: { 'Content-Type': 'application/json' } }
            )
        ) as any;

        const caps = await loadCapabilities();
        expect(caps).toEqual({
            mode: 'local',
            multi_user: false,
            auth_required: false,
            skattekonto_enabled: false,
        });
        expect(getCapabilities()).toEqual(caps);
    });

    it('parses incoming_email_domain when configured and omits when empty', async () => {
        globalThis.fetch = vi.fn().mockResolvedValueOnce(
            new Response(
                JSON.stringify({
                    mode: 'server',
                    multi_user: true,
                    auth_required: true,
                    incoming_email_domain: 'email.kvittoburken.se',
                }),
                { status: 200, headers: { 'Content-Type': 'application/json' } }
            )
        ) as any;

        const caps = await loadCapabilities();
        expect(caps).toEqual({
            mode: 'server',
            multi_user: true,
            auth_required: true,
            incoming_email_domain: 'email.kvittoburken.se',
            skattekonto_enabled: false,
        });

        globalThis.fetch = vi.fn().mockResolvedValueOnce(
            new Response(
                JSON.stringify({
                    mode: 'server',
                    multi_user: true,
                    auth_required: true,
                    incoming_email_domain: '   ',
                }),
                { status: 200, headers: { 'Content-Type': 'application/json' } }
            )
        ) as any;

        const capsEmpty = await loadCapabilities();
        expect('incoming_email_domain' in capsEmpty).toBe(false);
    });

    it('parses skattekonto_enabled when true in server mode', async () => {
        globalThis.fetch = vi.fn().mockResolvedValue(
            new Response(
                JSON.stringify({
                    mode: 'server',
                    multi_user: true,
                    auth_required: true,
                    skattekonto_enabled: true,
                }),
                { status: 200, headers: { 'Content-Type': 'application/json' } }
            )
        ) as any;

        const caps = await loadCapabilities();
        expect(caps.skattekonto_enabled).toBe(true);
    });

    it('falls back to server defaults when endpoint fails', async () => {
        globalThis.fetch = vi.fn().mockRejectedValue(new Error('network error')) as any;

        const caps = await loadCapabilities();
        expect(caps).toEqual({
            mode: 'server',
            multi_user: true,
            auth_required: true,
            skattekonto_enabled: false,
        });
    });
});
