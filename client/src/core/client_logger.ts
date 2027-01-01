import {
    ConsoleInterceptor,
    ClientLogQueue,
    HttpLogTransport,
} from '@tingdahl/tsutils/logging';
import {
    API_CLIENT_LOGS_PATH,
    HEADER_AUTHORIZATION,
    getAuthBearerString,
} from './common.js';

const CLIENT_LOG_MAX_PER_MINUTE = 10;
const CLIENT_LOG_MAX_PER_SESSION = 50;
const CLIENT_LOG_MAX_PENDING_QUEUE = 10;
const CLIENT_LOG_MAX_EVENT_LENGTH = 48;
const CLIENT_LOG_MAX_MESSAGE_LENGTH = 300;
const CLIENT_LOG_BATCH_INTERVAL_MS = 2_000;
const CLIENT_LOG_MAX_BATCH_SIZE = 20;

export interface ClientLoggerOptions {
    getToken: () => Promise<string | null>;
    endpoint?: string;
    batchIntervalMs?: number;
    fetchFn?: typeof fetch;
    attachLifecycleListeners?: boolean;
}

/**
 * Captures browser console warnings/errors and uncaught runtime errors,
 * buffers them until authenticated server mode is ready, and forwards them
 * in rate-limited batches to `POST /api/v1/client-logs`.
 */
export class ClientLogger {
    private readonly transport: HttpLogTransport;
    private readonly queue: ClientLogQueue;
    private readonly interceptor: ConsoleInterceptor;
    private ready = false;

    constructor(options: ClientLoggerOptions) {
        const endpoint = options.endpoint ?? API_CLIENT_LOGS_PATH;
        this.transport = new HttpLogTransport({
            endpoint,
            batchIntervalMs: options.batchIntervalMs ?? CLIENT_LOG_BATCH_INTERVAL_MS,
            maxBatchSize: CLIENT_LOG_MAX_BATCH_SIZE,
            fetchFn: options.fetchFn,
            attachLifecycleListeners: options.attachLifecycleListeners,
            getHeaders: async () => {
                const token = await options.getToken();
                if (!token) {
                    return null;
                }
                return { [HEADER_AUTHORIZATION]: getAuthBearerString(token) };
            },
        });

        this.queue = new ClientLogQueue({
            isReady: () => this.ready,
            onDispatch: (entry) => this.transport.enqueue(entry),
            maxPerMinute: CLIENT_LOG_MAX_PER_MINUTE,
            maxPerSession: CLIENT_LOG_MAX_PER_SESSION,
            maxPendingQueue: CLIENT_LOG_MAX_PENDING_QUEUE,
            maxEventLength: CLIENT_LOG_MAX_EVENT_LENGTH,
            maxMessageLength: CLIENT_LOG_MAX_MESSAGE_LENGTH,
            getRoute: () => (typeof window !== 'undefined' ? window.location.pathname : undefined),
        });

        this.interceptor = new ConsoleInterceptor(
            (level, event, message) => {
                this.queue.enqueue(level, event, message);
            },
            { captureGlobalErrors: true }
        );
    }

    start(): void {
        this.interceptor.start();
    }

    setReady(ready: boolean): void {
        const becameReady = !this.ready && ready;
        this.ready = ready;
        if (becameReady) {
            this.queue.flush();
        }
    }

    flush(): Promise<void> {
        this.queue.flush();
        return this.transport.flush();
    }

    stop(): void {
        this.ready = false;
        this.interceptor.stop();
        this.queue.destroy();
        this.transport.destroy();
    }
}

export function createClientLogger(options: ClientLoggerOptions): ClientLogger {
    return new ClientLogger(options);
}
