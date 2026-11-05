/* NestorPOS_Store — interacción del storefront. Sin dependencias: la página funciona
   sin JS (formularios normales) y esto sólo la mejora (mejora progresiva). */
(function () {
  'use strict';
  var $ = function (s, r) { return (r || document).querySelector(s); };
  var $$ = function (s, r) { return Array.prototype.slice.call((r || document).querySelectorAll(s)); };
  var esc = function (s) { return String(s == null ? '' : s).replace(/[&<>"']/g, function (c) { return ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]; }); };

  // ---- Barra de anuncios rotativa ----
  $$('[data-rotate]').forEach(function (bar) {
    var items = $$('span', bar);
    if (items.length < 2) return;
    var i = 0;
    setInterval(function () {
      items[i].hidden = true;
      i = (i + 1) % items.length;
      items[i].hidden = false;
    }, 4500);
  });

  // ---- Menú lateral, mega menú y búsqueda emergente ----
  var drawer = $('#drawer');
  function openDrawer() { if (drawer) { drawer.hidden = false; document.body.style.overflow = 'hidden'; } }
  function closeDrawer() { if (drawer) { drawer.hidden = true; document.body.style.overflow = ''; } }
  $$('[data-drawer-open]').forEach(function (b) { b.addEventListener('click', openDrawer); });
  $$('[data-drawer-close]').forEach(function (b) { b.addEventListener('click', closeDrawer); });

  var mega = $('#mega');
  var megaBtn = $('[data-mega]');
  if (mega && megaBtn) {
    megaBtn.addEventListener('click', function (e) {
      e.stopPropagation();
      var open = mega.hidden;
      mega.hidden = !open;
      megaBtn.setAttribute('aria-expanded', String(open));
    });
    document.addEventListener('click', function (e) {
      if (!mega.hidden && !mega.contains(e.target)) { mega.hidden = true; megaBtn.setAttribute('aria-expanded', 'false'); }
    });
  }

  // En los resultados de búsqueda el cursor queda en el buscador para afinar la
  // búsqueda (sólo en escritorio: en celular abriría el teclado encima de la lista).
  if (location.pathname === '/buscar' && window.matchMedia('(min-width: 1024px)').matches) {
    var sq = $('.search input[name="q"]');
    if (sq && document.activeElement === document.body) { sq.focus(); var n = sq.value.length; try { sq.setSelectionRange(n, n); } catch (e) {} }
  }

  $$('[data-search-open]').forEach(function (b) {
    b.addEventListener('click', function () {
      var pop = $('.search-pop');
      if (!pop) return;
      pop.hidden = !pop.hidden;
      if (!pop.hidden) { var i = $('input', pop); if (i) i.focus(); }
    });
  });

  document.addEventListener('keydown', function (e) {
    if (e.key !== 'Escape') return;
    closeDrawer();
    if (mega) mega.hidden = true;
    $$('.search__suggest').forEach(function (s) { s.hidden = true; });
    var f = $('.filters.is-open'); if (f) f.classList.remove('is-open');
  });

  // ---- Autocompletado del buscador ----
  $$('[data-suggest]').forEach(function (form) {
    var input = $('input[name=q]', form);
    var box = $('.search__suggest', form);
    if (!input || !box) return;
    var timer = null, active = -1, last = '';
    function render(items, q) {
      if (!items.length) { box.hidden = true; return; }
      box.innerHTML = items.map(function (it, i) {
        var img = it.image ? '<img src="' + esc(it.image) + '" alt="">' : '<span class="ph"></span>';
        return '<a class="suggest__item" data-i="' + i + '" href="' + esc(it.url) + '">' + img +
          '<span>' + esc(it.name) + '<small>' + esc(it.dept || '') + '</small></span><strong>' + esc(it.price) + '</strong></a>';
      }).join('') + '<a class="suggest__all" href="/buscar?q=' + encodeURIComponent(q) + '">Ver todos los resultados de «' + esc(q) + '»</a>';
      box.hidden = false; active = -1;
    }
    input.addEventListener('input', function () {
      clearTimeout(timer);
      var q = input.value.trim();
      if (q.length < 2) { box.hidden = true; return; }
      timer = setTimeout(function () {
        if (q === last) return;
        last = q;
        fetch('/api/sugerencias?q=' + encodeURIComponent(q), { headers: { Accept: 'application/json' } })
          .then(function (r) { return r.json(); })
          .then(function (d) { if (input.value.trim() === q) render(d.items || [], q); })
          .catch(function () { box.hidden = true; });
      }, 180);
    });
    input.addEventListener('keydown', function (e) {
      var links = $$('.suggest__item', box);
      if (box.hidden || !links.length) return;
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        active = (active + (e.key === 'ArrowDown' ? 1 : -1) + links.length) % links.length;
        links.forEach(function (l, i) { l.classList.toggle('is-active', i === active); });
      } else if (e.key === 'Enter' && active >= 0) {
        e.preventDefault(); location.href = links[active].href;
      }
    });
    input.addEventListener('blur', function () { setTimeout(function () { box.hidden = true; }, 160); });
  });

  // ---- Carrusel del héroe ----
  $$('[data-slider]').forEach(function (sl) {
    var track = $('.slider__track', sl);
    var slides = $$('.slide', sl);
    if (!track || slides.length < 2) return;
    var dots = $('.slider__dots', sl);
    var idx = 0;
    if (dots) {
      dots.innerHTML = slides.map(function (_, i) { return '<button type="button" aria-label="Banner ' + (i + 1) + '"></button>'; }).join('');
      $$('button', dots).forEach(function (b, i) { b.addEventListener('click', function () { go(i); }); });
    }
    function go(i) {
      idx = (i + slides.length) % slides.length;
      track.scrollTo({ left: slides[idx].offsetLeft, behavior: 'smooth' });
      mark();
    }
    function mark() { if (dots) $$('button', dots).forEach(function (b, i) { b.classList.toggle('is-active', i === idx); }); }
    var prev = $('.slider__nav--prev', sl), next = $('.slider__nav--next', sl);
    if (prev) prev.addEventListener('click', function () { go(idx - 1); });
    if (next) next.addEventListener('click', function () { go(idx + 1); });
    track.addEventListener('scroll', function () {
      var i = Math.round(track.scrollLeft / track.clientWidth);
      if (i !== idx) { idx = i; mark(); }
    }, { passive: true });
    mark();
    // Duración por pieza (como la propaganda de npos): data-dur > 0 manda; si no,
    // una imagen dura lo del carrusel y un video avanza al terminar (tope 5 min).
    // Sólo se reproduce el video visible. data-autoplay = 0: no avanza solo.
    var secs = parseInt(sl.getAttribute('data-autoplay') || '0', 10);
    var auto = secs > 0 && !matchMedia('(prefers-reduced-motion: reduce)').matches;
    var timer = null, hover = false, shown = -1;
    slides.forEach(function (s) { var v = $('video', s); if (v) v.loop = false; });
    function schedule() {
      clearTimeout(timer);
      slides.forEach(function (s, i) {
        var v = $('video', s);
        if (!v) return;
        if (i === idx) { if (shown !== idx) { try { v.currentTime = 0; } catch (e) {} } v.play().catch(function () {}); }
        else v.pause();
      });
      shown = idx;
      if (!auto) return;
      var s = slides[idx], v = $('video', s), d = parseInt(s.getAttribute('data-dur') || '0', 10);
      var ms = d > 0 ? d * 1000 : (v ? 300000 : secs * 1000);
      timer = setTimeout(function () { if (hover || document.hidden) schedule(); else go(idx + 1); }, ms);
    }
    slides.forEach(function (s) {
      var v = $('video', s);
      if (v) v.addEventListener('ended', function () {
        if (slides[idx] === s && auto && !(parseInt(s.getAttribute('data-dur') || '0', 10) > 0)) go(idx + 1);
        else { v.currentTime = 0; v.play().catch(function () {}); }
      });
    });
    var markOrig = mark;
    mark = function () { markOrig(); schedule(); };
    sl.addEventListener('mouseenter', function () { hover = true; });
    sl.addEventListener('mouseleave', function () { hover = false; });
    schedule();
  });

  // Video del carrusel con audio: el navegador sólo deja reproducirlo en silencio
  // hasta que la persona lo pida; este botón lo activa o lo vuelve a silenciar.
  document.addEventListener('click', function (e) {
    var b = e.target.closest && e.target.closest('[data-sound]');
    if (!b) return;
    e.preventDefault(); e.stopPropagation();
    var v = b.parentNode.querySelector('video');
    if (!v) return;
    v.muted = !v.muted;
    if (!v.muted) v.play().catch(function () {});
    b.setAttribute('aria-pressed', String(!v.muted));
    b.setAttribute('aria-label', v.muted ? 'Activar sonido' : 'Silenciar');
  }, true);

  // ---- Carriles de productos con flechas (escritorio) ----
  function wireRail(rail) {
    if (rail.parentNode.classList.contains('rail-wrap')) return;
    var wrap = document.createElement('div');
    wrap.className = 'rail-wrap';
    rail.parentNode.insertBefore(wrap, rail);
    wrap.appendChild(rail);
    ['prev', 'next'].forEach(function (dir) {
      var b = document.createElement('button');
      b.type = 'button';
      b.className = 'rail-btn rail-btn--' + dir;
      b.setAttribute('aria-label', dir === 'prev' ? 'Anteriores' : 'Siguientes');
      b.innerHTML = '<svg class="ic" viewBox="0 0 24 24"><path d="' + (dir === 'prev' ? 'm15 6-6 6 6 6' : 'm9 6 6 6-6 6') + '"/></svg>';
      b.addEventListener('click', function () { rail.scrollBy({ left: (dir === 'prev' ? -1 : 1) * rail.clientWidth * 0.85, behavior: 'smooth' }); });
      wrap.appendChild(b);
    });
  }
  $$('[data-rail]').forEach(function (r) { if (r.classList.contains('rail')) wireRail(r); });

  // ---- Pestañas ----
  $$('[data-tabs]').forEach(function (box) {
    var tabs = $$('.tabs__tab', box);
    tabs.forEach(function (t) {
      t.addEventListener('click', function () {
        tabs.forEach(function (x) {
          var on = x === t;
          x.classList.toggle('is-active', on);
          x.setAttribute('aria-selected', String(on));
          var p = document.getElementById(x.getAttribute('data-tab'));
          if (p) p.hidden = !on;
        });
      });
    });
  });

  // ---- Cantidades ----
  document.addEventListener('click', function (e) {
    var b = e.target.closest('[data-step]');
    if (!b) return;
    var box = b.closest('.qty');
    var input = box && $('input', box);
    if (!input) return;
    var bulk = input.hasAttribute('data-bulk');
    var step = bulk ? 0.5 : 1;
    var v = parseFloat(String(input.value).replace(',', '.')) || 0;
    v = Math.max(bulk ? 0.5 : 1, Math.round((v + step * parseInt(b.getAttribute('data-step'), 10)) * 100) / 100);
    input.value = bulk ? String(v) : String(Math.round(v));
    input.dispatchEvent(new Event('change', { bubbles: true }));
  });

  // ---- Captura de cantidades: texto con filtro, nunca type=number (acepta e/+/-, cambia
  // con la rueda del ratón). Piezas = enteros; granel (data-bulk) = un separador decimal.
  // Se conserva la posición del cursor para poder corregir una cifra en medio. ----
  document.addEventListener('input', function (e) {
    var input = e.target;
    if (!input.matches || !input.matches('.qty input')) return;
    var bulk = input.hasAttribute('data-bulk');
    var pos = input.selectionStart, before = input.value;
    var clean = before.replace(',', '.').replace(bulk ? /[^\d.]/g : /\D/g, '');
    if (bulk) { var i = clean.indexOf('.'); if (i >= 0) clean = clean.slice(0, i + 1) + clean.slice(i + 1).replace(/\./g, ''); }
    if (clean !== before) {
      input.value = clean;
      var d = before.length - clean.length;
      try { input.setSelectionRange(Math.max(0, pos - d), Math.max(0, pos - d)); } catch (_) {}
    }
  });

  // ---- Envío automático de filtros, orden y cantidades del carrito ----
  var autoTimer = null;
  document.addEventListener('change', function (e) {
    var el = e.target;
    if (!el.hasAttribute || !el.hasAttribute('data-autosubmit')) return;
    var form = el.form;
    if (!form) return;
    clearTimeout(autoTimer);
    autoTimer = setTimeout(function () { form.submit(); }, el.tagName === 'INPUT' && el.type !== 'radio' && el.type !== 'checkbox' ? 450 : 0);
  });

  $$('[data-filters-open]').forEach(function (b) { b.addEventListener('click', function () { var f = $('#filters'); if (f) f.classList.add('is-open'); }); });
  $$('[data-filters-close]').forEach(function (b) { b.addEventListener('click', function () { var f = $('#filters'); if (f) f.classList.remove('is-open'); }); });

  // ---- Agregar al carrito sin recargar ----
  var toast = $('#toast'), toastTimer = null;
  function showToast(html) {
    if (!toast) return;
    toast.innerHTML = html;
    toast.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () { toast.hidden = true; }, 3800);
  }
  function setCount(n) {
    $$('[data-cart-count]').forEach(function (b) { b.textContent = n; b.hidden = !n; });
  }
  document.addEventListener('submit', function (e) {
    var form = e.target;
    if (!form.hasAttribute('data-add')) return;
    e.preventDefault();
    var btn = $('button[type=submit]', form);
    if (btn) btn.disabled = true;
    fetch(form.action, { method: 'POST', body: new URLSearchParams(new FormData(form)), headers: { Accept: 'application/json', 'X-Requested-With': 'fetch' } })
      .then(function (r) { return r.json(); })
      .then(function (d) {
        if (!d.ok) { showToast('<span>' + esc(d.message || 'No se pudo agregar') + '</span>'); return; }
        setCount(d.count);
        var u = form.querySelector('[name=u]');
        openCart(u ? u.value : '');
        if (btn && btn.classList.contains('round-add')) {
          btn.classList.add('is-done');
          setTimeout(function () { btn.classList.remove('is-done'); }, 1200);
        }
      })
      .catch(function () { form.submit(); })
      .then(function () { if (btn) btn.disabled = false; });
  });

  // ---- Checkout: elegir una dirección guardada de la cuenta ----
  var addrPick = $('[data-addr-pick]');
  if (addrPick) addrPick.addEventListener('change', function () {
    var o = addrPick.options[addrPick.selectedIndex];
    ['street', 'colony', 'zip', 'city', 'refs'].forEach(function (k) {
      var el = document.querySelector('[data-checkout] [name="' + k + '"]');
      if (el) el.value = o.getAttribute('data-' + k) || '';
    });
  });

  // ---- Panel lateral del carrito ----
  // Se abre al agregar un producto y con el ícono del carrito. El servidor manda el
  // panel ya armado (/carrito/panel: misma lógica que /carrito); aquí sólo se pinta
  // y se cambian cantidades sin recargar. Sin JS, todo sigue yendo a /carrito.
  var drawer = $('#cartdrawer'), panel = drawer && $('[data-cart-panel]', drawer), lastFocus = null;
  function loadPanel(highlight) {
    return fetch('/carrito/panel', { cache: 'no-store', headers: { 'X-Requested-With': 'fetch' } })
      .then(function (r) { if (!r.ok) throw new Error(r.status); return r.text(); })
      .then(function (html) {
        panel.innerHTML = html;
        if (highlight) {
          $$('.cline', panel).forEach(function (row) {
            if (row.getAttribute('data-uuid') === highlight) { row.classList.add('is-new'); row.scrollIntoView({ block: 'nearest' }); }
          });
        }
      });
  }
  function openCart(highlight) {
    if (!drawer) { location.href = '/carrito'; return; }
    loadPanel(highlight).then(function () {
      if (drawer.hidden) {
        lastFocus = document.activeElement;
        drawer.hidden = false;
        document.body.classList.add('cart-open');
        requestAnimationFrame(function () { drawer.classList.add('is-open'); panel.focus(); });
      }
    }).catch(function () { location.href = '/carrito'; });
  }
  function closeCart() {
    if (!drawer || drawer.hidden) return;
    drawer.classList.remove('is-open');
    document.body.classList.remove('cart-open');
    setTimeout(function () { drawer.hidden = true; }, 220);
    if (lastFocus && lastFocus.focus) lastFocus.focus();
  }
  if (drawer) {
    document.addEventListener('click', function (e) {
      var link = e.target.closest('a.cart-link');
      if (link && !e.metaKey && !e.ctrlKey && !e.shiftKey) { e.preventDefault(); openCart(''); return; }
      if (e.target.closest('[data-cart-close]')) closeCart();
    });
    document.addEventListener('keydown', function (e) { if (e.key === 'Escape') closeCart(); });
    // Cambiar cantidad o quitar dentro del panel: se guarda y se vuelve a pintar.
    var qtyTimer = null;
    var sendLine = function (form) {
      panel.classList.add('is-busy');
      fetch(form.action, { method: 'POST', body: new URLSearchParams(new FormData(form)), headers: { Accept: 'application/json', 'X-Requested-With': 'fetch' } })
        .then(function (r) { return r.json(); })
        .then(function (d) { if (d && d.ok) setCount(d.count); return loadPanel(''); })
        .catch(function () { location.href = '/carrito'; })
        .then(function () { panel.classList.remove('is-busy'); });
    };
    panel.addEventListener('change', function (e) {
      var form = e.target.closest('form[data-panel-line]');
      if (!form) return;
      clearTimeout(qtyTimer);
      qtyTimer = setTimeout(function () { sendLine(form); }, e.target.matches('input[name=q]') ? 350 : 0);
    });
    panel.addEventListener('submit', function (e) {
      var form = e.target.closest('form[data-panel-line]');
      if (!form) return;
      e.preventDefault();
      sendLine(form);
    });
  }

  // ---- Vista previa del editor: la navegación dentro del iframe sigue mostrando el
  // BORRADOR (sin esto, un clic en un departamento mostraría lo publicado). ----
  if (document.body.classList.contains('is-preview')) {
    document.addEventListener('click', function (e) {
      var a = e.target.closest('a[href^="/"]');
      if (!a || a.target === '_blank') return;
      var u = new URL(a.getAttribute('href'), location.origin);
      if (u.searchParams.get('_preview') !== '1') { u.searchParams.set('_preview', '1'); a.setAttribute('href', u.pathname + u.search + u.hash); }
    }, true);
    $$('form[method=get], form:not([method])').forEach(function (f) {
      if (!$('input[name=_preview]', f)) f.appendChild(Object.assign(document.createElement('input'), { type: 'hidden', name: '_preview', value: '1' }));
    });
  }

  // ---- Checkout: mostrar sólo lo que aplica a la forma de entrega ----
  var co = $('[data-checkout]');
  if (co) {
    var sync = function () {
      var sel = $('input[name=delivery]:checked', co);
      var mode = sel ? sel.value : 'pickup';
      $$('[data-for]').forEach(function (el) {
        var on = el.getAttribute('data-for') === mode;
        el.hidden = !on;
        // Los radios de la lista oculta se deshabilitan: así no viaja un método de
        // pago que no aplica a la entrega elegida.
        $$('input', el).forEach(function (i) { i.disabled = !on; });
      });
    };
    $$('input[name=delivery]', co).forEach(function (r) { r.addEventListener('change', sync); });
    sync();
    var rfcToggle = $('[data-toggle-rfc]', co);
    if (rfcToggle) rfcToggle.addEventListener('change', function () { var f = $('[data-rfc]', co); if (f) f.hidden = !rfcToggle.checked; });
  }

  // Galería de la ficha: la miniatura cambia la foto grande (sin JS, abre la foto).
  document.addEventListener('click', function (e) {
    var a = e.target.closest && e.target.closest('[data-gallery-md]')
    if (!a) return
    var main = document.querySelector('[data-gallery-main]')
    if (!main) return
    e.preventDefault()
    main.src = a.getAttribute('data-gallery-lg')
    main.srcset = a.getAttribute('data-gallery-md') + ' 720w, ' + a.getAttribute('data-gallery-lg') + ' 1200w'
    document.querySelectorAll('.pdp__thumb.is-on').forEach(function (x) { x.classList.remove('is-on') })
    a.classList.add('is-on')
  })
  // ---- Botón flotante «Subir» ----
  document.addEventListener('click', function (e) {
    var t = e.target.closest && e.target.closest('[data-top]');
    if (!t) return;
    e.preventDefault();
    window.scrollTo({ top: 0, behavior: 'smooth' });
  });
  // ---- Video de YouTube: se carga (sin rastreo) sólo al pulsar reproducir ----
  document.addEventListener('click', function (e) {
    var b = e.target.closest && e.target.closest('.video__play');
    if (!b || document.body.classList.contains('is-editing')) return;
    var box = b.parentNode, id = box.getAttribute('data-yt');
    if (!/^[A-Za-z0-9_-]{11}$/.test(id || '')) return;
    var f = document.createElement('iframe');
    f.src = 'https://www.youtube-nocookie.com/embed/' + id + '?autoplay=1&rel=0';
    f.title = 'Video';
    f.allow = 'autoplay; encrypted-media; picture-in-picture; fullscreen';
    f.allowFullscreen = true;
    box.innerHTML = '';
    box.appendChild(f);
  });
})();
