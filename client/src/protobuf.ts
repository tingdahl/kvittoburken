// @ts-nocheck
// Re-export protobufjs/minimal for browser ESM usage.
import protobuf from "https://cdn.jsdelivr.net/npm/protobufjs@7.2.6/minimal/+esm";
import Long from "https://cdn.jsdelivr.net/npm/long@5.2.3/+esm";

// Configure protobufjs to use long.js
protobuf.util.Long = Long;
protobuf.configure();

export const Reader = protobuf.Reader;
export const Writer = protobuf.Writer;
export const util = protobuf.util;
export const roots = protobuf.roots;
export const rpc = protobuf.rpc;
export const configure = protobuf.configure;
export { Long };
export default protobuf;
