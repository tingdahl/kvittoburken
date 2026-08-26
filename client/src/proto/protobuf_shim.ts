// @ts-ignore
import "../vendor/protobufjs/protobuf.min.js";

// @ts-ignore
const protobuf = (globalThis as any).protobuf || (window as any).protobuf || {};

export const roots = protobuf.roots || {};
export const Reader = protobuf.Reader;
export const Writer = protobuf.Writer;
export const util = protobuf.util;
export default protobuf;
