import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { createClientLogger, type ClientLogger } from './client_logger.js';
import { API_CLIENT_LOGS_PATH } from './common.js';

describe('ClientLogger', () => {
    const originalWarn = console.warn;
    const originalError = console.error;
    let logger: ClientLogger | null = null;

    beforeEach(() => {
        vi.useFakeTimers();
    });

    afterEach(() => {
        logger?.stop();
        logger = null;
        console.warn = originalWarn;
        console.error = originalError;
        vi.useRealTimers();
        window.history.replaceState({}, '', '/');
    });

    it('buffers logs before ready and flushes batched POST with Bearer token and pathname-only route', async () => {
        window.history.replaceState({}, '', '/app/transactions?token=secret#frag');
        const fetchMock = vi.fn().mockResolvedValue(new Response(null, { status: 204 }));
        logger = createClientLogger({
            getToken: async () => 'jwt-abc',
            batchIntervalMs: 1_500,
            fetchFn: fetchMock,
            attachLifecycleListeners: false,
        });
        vi.spyOn(console, 'warn').mockImplementation(() => {});
        vi.spyOn(console, 'error').mockImplementation(() => {});

        logger.start();
        console.warn('[Bootstrap] Early warning');
        console.error('[Init] Failed to load');

        expect(fetchMock).not.toHaveBeenCalled();

        logger.setReady(true);
        await vi.advanceTimersByTimeAsync(1_500);

        expect(fetchMock).toHaveBeenCalledTimes(1);
        const [url, init] = fetchMock.mock.calls[0];
        expect(url).toBe(API_CLIENT_LOGS_PATH);
        expect(init.method).toBe('POST');
        expect(init.keepalive).toBe(true);
        expect(init.headers).toMatchObject({
            'Content-Type': 'application/json',
            Authorization: 'Bearer jwt-abc',
        });

        const body = JSON.parse(init.body);
        expect(body.entries).toHaveLength(2);
        expect(body.entries[0]).toMatchObject({
            level: 'warn',
            event: 'Bootstrap',
            message: '[Bootstrap] Early warning',
            route: '/app/transactions',
        });
        expect(body.entries[1]).toMatchObject({
            level: 'error',
            event: 'Init',
            message: '[Init] Failed to load',
            route: '/app/transactions',
        });
    });

    it('skips network request when getToken returns null', async () => {
        const fetchMock = vi.fn();
        logger = createClientLogger({
            getToken: async () => null,
            fetchFn: fetchMock,
            attachLifecycleListeners: false,
        });
        vi.spyOn(console, 'error').mockImplementation(() => {});

        logger.start();
        logger.setReady(true);
        console.error('[NoToken] Should not POST');

        await logger.flush();
        expect(fetchMock).not.toHaveBeenCalled();
    });

    it('swallows fetch errors without triggering recursive console.error calls', async () => {
        const fetchMock = vi.fn().mockRejectedValue(new Error('offline'));
        logger = createClientLogger({
            getToken: async () => 'jwt-abc',
            fetchFn: fetchMock,
            attachLifecycleListeners: false,
        });
        const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});

        logger.start();
        logger.setReady(true);
        console.error('[Boom] Original failure');

        await logger.flush();
        expect(fetchMock).toHaveBeenCalledTimes(1);
        expect(errorSpy).toHaveBeenCalledTimes(1);
    });

    it('captures window error and unhandledrejection events', async () => {
        const fetchMock = vi.fn().mockResolvedValue(new Response(null, { status: 204 }));
        logger = createClientLogger({
            getToken: async () => 'jwt-abc',
            fetchFn: fetchMock,
            attachLifecycleListeners: false,
        });

        logger.start();
        logger.setReady(true);

        window.dispatchEvent(new ErrorEvent('error', { message: 'Uncaught crash', error: new Error('kaboom') }));
        const rej = new Event('unhandledrejection') as PromiseRejectionEvent;
        Object.defineProperty(rej, 'reason', { value: new TypeError('bad promise') });
        window.dispatchEvent(rej);

        await logger.flush();

        expect(fetchMock).toHaveBeenCalledTimes(1);
        const body = JSON.parse(fetchMock.mock.calls[0][1].body);
        expect(body.entries).toHaveLength(2);
        expect(body.entries[0]).toMatchObject({
            level: 'error',
            event: 'uncaught_error',
            message: 'Error: kaboom',
        });
        expect(body.entries[1]).toMatchObject({
            level: 'error',
            event: 'unhandled_rejection',
            message: 'TypeError: bad promise',
        });
    });
});
