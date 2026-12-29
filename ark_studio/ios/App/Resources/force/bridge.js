/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

// The host transfers a private message port to this local document. No Java object is exposed.
(() => {
    // Cap backing-store DPR at 2x inside the embedded Android graph WebView so 2.75x–4x
    // flagship phones rasterize 2x–4x fewer pixels per frame while keeping vectors razor-sharp.
    try {
        const rawDpr = Number(window.devicePixelRatio) || 1;
        if (rawDpr > 2) {
            Object.defineProperty(window, "devicePixelRatio", {
                configurable: true,
                get: () => 2,
            });
        }
    } catch (_) {}
    // Android 11 can still ship Chromium 83; the graph uses the later replaceChildren API.
    if (!Element.prototype.replaceChildren) Element.prototype.replaceChildren = function (...children) {
        this.textContent = "";
        this.append(...children);
    };
    let port;
    const queue = [];
    window.ArkForce = { postMessage(message) {
        if (port) port.postMessage(message);
        else queue.push(message);
    } };
    window.addEventListener("message", event => {
        if (port || event.data !== "ark-force-connect" || !event.ports[0]) return;
        port = event.ports[0];
        port.onmessage = reply => window.arkForce?.receive?.(JSON.parse(reply.data));
        for (const message of queue.splice(0)) port.postMessage(message);
    });
    const report = message => window.ArkForce.postMessage(JSON.stringify({type:"error", message:String(message)}));
    window.addEventListener("error", event => report(event.message));
    window.addEventListener("unhandledrejection", event => report(event.reason));

    // Touch long-press fallback (500ms) for GraphView and Resources canvases so touch devices
    // reliably open the right-click context menu when >10px movement or multi-touch cancels.
    const LONG_PRESS_MS = 500;
    const MOVE_SLOP_PX = 10;
    const activeTouches = new Set();
    let press = null;
    let firedPointerId = null;
    let dispatching = false;
    const cancelLongPress = () => {
        if (press) {
            clearTimeout(press.timer);
            press = null;
        }
    };
    document.addEventListener("pointerdown", e => {
        if (dispatching || e.pointerType !== "touch") return;
        activeTouches.add(e.pointerId);
        if (activeTouches.size > 1) {
            cancelLongPress();
            return;
        }
        const target = e.target;
        if (!target || target.tagName !== "CANVAS") {
            cancelLongPress();
            return;
        }
        cancelLongPress();
        const state = {
            target,
            pointerId: e.pointerId,
            x: e.clientX,
            y: e.clientY,
            timer: 0,
        };
        state.timer = setTimeout(() => {
            if (press !== state || activeTouches.size !== 1) return;
            press = null;
            firedPointerId = state.pointerId;
            dispatching = true;
            try {
                const base = {
                    bubbles: true,
                    cancelable: true,
                    clientX: state.x,
                    clientY: state.y,
                    button: 2,
                    pointerId: state.pointerId,
                    pointerType: "mouse",
                };
                state.target.dispatchEvent(new PointerEvent("pointerdown", {...base, buttons: 2}));
                state.target.dispatchEvent(new MouseEvent("contextmenu", {
                    bubbles: true,
                    cancelable: true,
                    clientX: state.x,
                    clientY: state.y,
                    button: 2,
                }));
                state.target.dispatchEvent(new PointerEvent("pointerup", {...base, buttons: 0}));
            } finally {
                dispatching = false;
            }
        }, LONG_PRESS_MS);
        press = state;
    }, true);
    document.addEventListener("pointermove", e => {
        if (dispatching) return;
        if (firedPointerId === e.pointerId) {
            e.stopImmediatePropagation();
            e.preventDefault();
            return;
        }
        if (press && press.pointerId === e.pointerId) {
            if (Math.hypot(e.clientX - press.x, e.clientY - press.y) > MOVE_SLOP_PX) {
                cancelLongPress();
            }
        }
    }, true);
    const endTouch = e => {
        if (dispatching) return;
        if (e.pointerType === "touch") activeTouches.delete(e.pointerId);
        if (press && press.pointerId === e.pointerId) cancelLongPress();
        if (firedPointerId === e.pointerId) {
            firedPointerId = null;
            e.stopImmediatePropagation();
            e.preventDefault();
        }
    };
    document.addEventListener("pointerup", endTouch, true);
    document.addEventListener("pointercancel", endTouch, true);
    document.addEventListener("contextmenu", () => {
        if (!dispatching) cancelLongPress();
    }, true);
})();
