// Registers the service worker (/sw.js) that makes the book installable and
// readable offline. A file, not inline: via's CSP admits only listed scripts.
if ("serviceWorker" in navigator) navigator.serviceWorker.register("/sw.js");
