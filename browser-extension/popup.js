// Popup toggle: asks the service worker to apply/clear the proxy and
// reflects the stored state. It never claims the VPN app itself is
// connected — only that the browser proxy setting is on or off.

const button = document.getElementById("toggle");
const status = document.getElementById("status");
let enabled = false;

function render() {
  button.textContent = enabled
    ? "خاموش‌کردن پروکسی مرورگر"
    : "روشن‌کردن پروکسی مرورگر";
  button.classList.toggle("off", !enabled);
  status.textContent = enabled
    ? "پروکسی مرورگر روشن است؛ مطمئن شوید برنامهٔ MLZ VPN وصل است."
    : "پروکسی مرورگر خاموش است؛ مرورگر مستقیم وصل می‌شود.";
}

chrome.runtime.sendMessage({ type: "mlz-get-proxy" }, (response) => {
  if (response && response.ok) {
    enabled = response.enabled === true;
  }
  render();
});

button.addEventListener("click", () => {
  const next = !enabled;
  chrome.runtime.sendMessage(
    { type: "mlz-set-proxy", enabled: next },
    (response) => {
      if (response && response.ok) {
        enabled = response.enabled === true;
        render();
      } else {
        status.textContent =
          "اعمال تنظیم پروکسی ناموفق بود: " +
          ((response && response.error) || "خطای نامشخص");
      }
    },
  );
});
