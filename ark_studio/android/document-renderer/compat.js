/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

// These APIs postdate Chromium 83. ARK's bundled diagram renderers use them
// on strings, array indices and structured graph/configuration data.
for (const prototype of [Array.prototype, String.prototype]) {
    if (!prototype.at) Object.defineProperty(prototype, "at", {
        configurable:true, writable:true, value:function(index) {
            let n = Math.trunc(Number(index)) || 0;
            if (n < 0) n += this.length;
            return n < 0 || n >= this.length ? undefined : this[n];
        }
    });
}
if (!Object.hasOwn) Object.hasOwn = (object, key) => Object.prototype.hasOwnProperty.call(object,key);
if (!String.prototype.replaceAll) Object.defineProperty(String.prototype,"replaceAll", {
    configurable:true, writable:true, value:function(search,replacement) {
        if (search instanceof RegExp) {
            if (!search.global) throw new TypeError("replaceAll requires a global RegExp");
            return this.replace(search,replacement);
        }
        const escaped=String(search).replace(/[.*+?^${}()|[\]\\]/g,"\\$&");
        return this.replace(new RegExp(escaped,"g"),replacement);
    }
});
if (!globalThis.structuredClone) globalThis.structuredClone = function copy(value, seen=new Map()) {
    if (value === null || typeof value !== "object") return value;
    if (seen.has(value)) return seen.get(value);
    if (value instanceof Date) return new Date(value.getTime());
    if (value instanceof RegExp) return new RegExp(value.source,value.flags);
    if (value instanceof ArrayBuffer) return value.slice(0);
    if (ArrayBuffer.isView(value)) return new value.constructor(copy(value.buffer,seen),value.byteOffset,value.length);
    let out = Array.isArray(value) ? [] : {};
    if (value instanceof Map) { out=new Map(); seen.set(value,out); for(const [k,v] of value)out.set(copy(k,seen),copy(v,seen)); }
    else if (value instanceof Set) { out=new Set(); seen.set(value,out); for(const v of value)out.add(copy(v,seen)); }
    else { seen.set(value,out); for(const key of Object.keys(value)) Object.defineProperty(out,key,{value:copy(value[key],seen),writable:true,configurable:true,enumerable:true}); }
    return out;
};
