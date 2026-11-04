// Analítica de la tienda (Google Analytics 4 y píxel de Meta), sólo si el comercio
// la configuró en el gestor (Tienda › SEO y analítica). Los IDs llegan en los
// data-* de esta misma etiqueta: así no hace falta script en línea (CSP).
(function () {
  var s = document.currentScript;
  if (!s) return;
  var ga = s.getAttribute('data-ga4'), px = s.getAttribute('data-pixel');
  if (ga && /^G-[A-Z0-9]+$/.test(ga)) {
    var g = document.createElement('script');
    g.async = true;
    g.src = 'https://www.googletagmanager.com/gtag/js?id=' + encodeURIComponent(ga);
    document.head.appendChild(g);
    window.dataLayer = window.dataLayer || [];
    window.gtag = function () { window.dataLayer.push(arguments); };
    window.gtag('js', new Date());
    window.gtag('config', ga);
  }
  if (px && /^\d+$/.test(px)) {
    var n = window.fbq = function () { n.callMethod ? n.callMethod.apply(n, arguments) : n.queue.push(arguments); };
    if (!window._fbq) window._fbq = n;
    n.push = n; n.loaded = true; n.version = '2.0'; n.queue = [];
    var f = document.createElement('script');
    f.async = true;
    f.src = 'https://connect.facebook.net/en_US/fbevents.js';
    document.head.appendChild(f);
    window.fbq('init', px);
    window.fbq('track', 'PageView');
  }
})();
