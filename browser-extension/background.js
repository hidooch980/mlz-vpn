// MLZ VPN browser extension (Manifest V3).
//
// Routes ONLY this browser's traffic through the local mixed proxy the
// MLZ VPN app exposes while connected (127.0.0.1:10809, the engine's
// LocalMixedPort default; SOCKS5 so DNS resolves at the proxy side).
// The extension cannot start the VPN and cannot prove the app is
// connected: if the app is off, enabling this makes pages fail to load
// until it is switched off again. The popup says so plainly.

const PROXY_HOST = "127.0.0.1";
const PROXY_PORT = 10809;

async function applyProxy(enabled) {
  if (enabled) {
    await chrome.proxy.settings.set({
      value: {
        mode: "fixed_servers",
        rules: {
          singleProxy: { scheme: "socks5", host: PROXY_HOST, port: PROXY_PORT },
          bypassList: ["localhost", "127.0.0.1", "<local>"],
        },
      },
      scope: "regular",
    });
  } else {
    await chrome.proxy.settings.clear({ scope: "regular" });
  }
  await chrome.storage.local.set({ mlzProxyEnabled: enabled });
  await chrome.action.setBadgeText({ text: enabled ? "ON" : "" });
  if (enabled) {
    await chrome.action.setBadgeBackgroundColor({ color: "#1a9e6b" });
  }
}

chrome.runtime.onMessage.addListener((message, _sender, sendResponse) => {
  if (message && message.type === "mlz-set-proxy") {
    applyProxy(Boolean(message.enabled))
      .then(() => sendResponse({ ok: true, enabled: Boolean(message.enabled) }))
      .catch((error) => sendResponse({ ok: false, error: String(error) }));
    return true; // async response
  }
  if (message && message.type === "mlz-get-proxy") {
    chrome.storage.local
      .get({ mlzProxyEnabled: false })
      .then((stored) => sendResponse({ ok: true, enabled: stored.mlzProxyEnabled === true }))
      .catch((error) => sendResponse({ ok: false, error: String(error) }));
    return true;
  }
  return false;
});

// Re-apply the stored choice after a browser restart so the badge and
// the proxy setting never disagree silently.
chrome.runtime.onStartup.addListener(async () => {
  const stored = await chrome.storage.local.get({ mlzProxyEnabled: false });
  await applyProxy(stored.mlzProxyEnabled === true);
});
