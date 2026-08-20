import * as proto from "./compiled_proto.js";

let loggingInitialized = false;

export function setupProtoLogging() {
    if (loggingInitialized) return;

    // Check query parameters and localStorage
    const urlParams = new URLSearchParams(window.location.search);
    const debugParam = urlParams.get('proto_debug');
    const localStorageDebug = localStorage.getItem('proto_debug');
    
    // Default to true on localhost if not explicitly disabled
    const isLocalhost = window.location.hostname === 'localhost' || window.location.hostname === '127.0.0.1';
    const isDebugEnabled = debugParam === 'true' || debugParam === '1' || localStorageDebug === 'true' || (debugParam !== 'false' && isLocalhost);

    // Expose helper to the global window object for easy toggling in the console
    (window as any).enableProtoDebug = (enable: boolean = true) => {
        localStorage.setItem('proto_debug', enable ? 'true' : 'false');
        console.log(`Proto debug ${enable ? 'enabled' : 'disabled'} in localStorage. Please reload the page to apply.`);
    };
    (window as any).disableProtoDebug = () => {
        (window as any).enableProtoDebug(false);
    };

    if (!isDebugEnabled) {
        return;
    }

    loggingInitialized = true;
    console.log(
        "%c🛠️ Protobuf Logging Interceptor Enabled!",
        "color: #10b981; font-weight: bold; font-size: 1.1em;"
    );

    // Helper to wrap a single message class
    function wrapMessageClass(className: string, messageClass: any) {
        if (typeof messageClass !== 'function') return;

        // Wrap decode
        if (typeof messageClass.decode === 'function' && !messageClass.decode.__wrapped) {
            const originalDecode = messageClass.decode;
            const newDecode = function(reader: any, length?: number, error?: any) {
                const decoded = originalDecode.call(messageClass, reader, length, error);
                
                // Try to get buffer size
                let size = 0;
                if (reader) {
                    if (reader.buf) {
                        size = reader.buf.byteLength || reader.buf.length || 0;
                    } else if (reader.byteLength || reader.length) {
                        size = reader.byteLength || reader.length || 0;
                    } else if (reader instanceof Uint8Array || ArrayBuffer.isView(reader) || reader instanceof ArrayBuffer) {
                        size = reader.byteLength || (reader as any).length || 0;
                    }
                }

                console.groupCollapsed(
                    `%c📥 [Proto Decode] %c${className} %c(${size ? size + ' bytes' : 'unknown size'})`,
                    "color: #3b82f6; font-weight: bold;",
                    "color: #1e293b; font-weight: bold;",
                    "color: #64748b; font-weight: normal; font-style: italic;"
                );
                console.log("Decoded Message Object:", decoded);
                console.trace("Decode Stack Trace");
                console.groupEnd();
                
                return decoded;
            };
            (newDecode as any).__wrapped = true;
            messageClass.decode = newDecode;
        }

        // Wrap encode
        if (typeof messageClass.encode === 'function' && !messageClass.encode.__wrapped) {
            const originalEncode = messageClass.encode;
            const newEncode = function(message: any, writer?: any) {
                const writerResult = originalEncode.call(messageClass, message, writer);
                
                // Wrap the finish method to get the final bytes when finish is called
                if (writerResult && typeof writerResult.finish === 'function' && !writerResult.finish.__wrapped) {
                    const originalFinish = writerResult.finish;
                    const newFinish = function() {
                        const bytes = originalFinish.call(writerResult);
                        
                        console.groupCollapsed(
                            `%c📤 [Proto Encode] %c${className} %c(${bytes.length} bytes)`,
                            "color: #10b981; font-weight: bold;",
                            "color: #1e293b; font-weight: bold;",
                            "color: #64748b; font-weight: normal; font-style: italic;"
                        );
                        console.log("Message to Encode:", message);
                        console.trace("Encode Stack Trace");
                        console.groupEnd();
                        
                        return bytes;
                    };
                    (newFinish as any).__wrapped = true;
                    writerResult.finish = newFinish;
                }
                
                return writerResult;
            };
            (newEncode as any).__wrapped = true;
            messageClass.encode = newEncode;
        }
    }

    // Recursively traverse namespaces and find message classes
    function traverseNamespace(obj: any, currentPath: string) {
        if (!obj || typeof obj !== 'object') return;
        
        for (const [key, value] of Object.entries(obj)) {
            const path = currentPath ? `${currentPath}.${key}` : key;
            if (typeof value === 'function' && value.prototype) {
                // This is likely a message class (constructor)
                wrapMessageClass(path, value);
            } else if (value && typeof value === 'object') {
                // This might be a sub-namespace
                traverseNamespace(value, path);
            }
        }
    }
    
    traverseNamespace(proto, "");
}
