// New-chapter alerts (push.go). The browser alone can make a push
// subscription, so this asks for one on the button's click and hands it to
// the server through the hidden #push-sub input and #push-save button.
(() => {
  const ok = "serviceWorker" in navigator && "PushManager" in window && "Notification" in window;
  const key = b64 => {
    const s = atob(b64.replace(/-/g, "+").replace(/_/g, "/"));
    return Uint8Array.from(s, c => c.charCodeAt(0));
  };
  document.addEventListener("click", async e => {
    const btn = e.target.closest("#push-on");
    if (!btn) return;
    try {
      if (await Notification.requestPermission() !== "granted") {
        btn.textContent = "Alerts are blocked for this site in your browser";
        return;
      }
      const reg = await navigator.serviceWorker.ready;
      const sub = await reg.pushManager.getSubscription() ||
        await reg.pushManager.subscribe({userVisibleOnly: true, applicationServerKey: key(btn.dataset.key)});
      const input = document.getElementById("push-sub");
      input.value = JSON.stringify(sub);
      input.dispatchEvent(new Event("input", {bubbles: true}));
      document.getElementById("push-save").click();
    } catch {
      btn.textContent = "This browser can’t take alerts";
    }
  });
  // Unsupported (iPhone Safari outside the home screen, old browsers): no button.
  if (!ok) {
    const hide = () => document.querySelectorAll(".push").forEach(el => el.hidden = true);
    hide();
    new MutationObserver(hide).observe(document.body, {childList: true, subtree: true});
  }
})();
