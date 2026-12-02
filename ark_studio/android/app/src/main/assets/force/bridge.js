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
})();
