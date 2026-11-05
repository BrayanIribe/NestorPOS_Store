/* Puente del editor visual. Sólo se carga en la vista previa en modo edición
   (?_preview=1&_edit=1 con sesión del editor). Marca los bloques (data-block),
   avisa al editor (ventana padre, mismo origen) qué se pulsó o arrastró, y recibe
   órdenes de seleccionar o desplazarse. No guarda nada: el editor decide. */
(function () {
  'use strict';
  if (window.parent === window) return;
  var ORIGIN = location.origin;
  function send(msg) { window.parent.postMessage(msg, ORIGIN); }
  function blockOf(el) {
    if (!el || !el.closest) return null;
    var b = el.closest('[data-block]');
    if (b) return b;
    var h = el.closest('header.hdr'); // encabezados de plantilla sin huecos
    if (h) { h.setAttribute('data-block', 'header'); h.setAttribute('data-label', 'Encabezado'); return h; }
    var f = el.closest('footer.ftr'); // pie mínimo de plantilla
    if (f) { f.setAttribute('data-block', 'footer'); f.setAttribute('data-label', 'Pie de página'); return f; }
    return null;
  }
  function idOf(b) { return b ? b.getAttribute('data-block') : ''; }

  // ---- barra de acciones del bloque elegido ----
  var bar = document.createElement('div');
  bar.className = 'edb-bar';
  bar.hidden = true;
  document.body.appendChild(bar);
  var hoverBox = document.createElement('div');
  hoverBox.className = 'edb-hover';
  hoverBox.hidden = true;
  document.body.appendChild(hoverBox);
  var selBox = document.createElement('div');
  selBox.className = 'edb-sel';
  selBox.hidden = true;
  document.body.appendChild(selBox);

  var selected = null;
  var ACTS = {
    section: [['up', 'Subir'], ['down', 'Bajar'], ['hide', 'Ocultar'], ['title', 'Escribir título'], ['settings', 'Ajustes']],
    hitem: [['settings', 'Ajustes']],
    other: [['settings', 'Ajustes']]
  };
  function kindOf(id) { return id.indexOf('s:') === 0 ? 'section' : id.indexOf('h:') === 0 ? 'hitem' : 'other'; } // f:, fl:, header, footer → Ajustes

  function place(box, el) {
    var r = el.getBoundingClientRect();
    box.style.top = (r.top + window.scrollY) + 'px';
    box.style.left = (r.left + window.scrollX) + 'px';
    box.style.width = r.width + 'px';
    box.style.height = r.height + 'px';
  }
  function drawBar() {
    if (!selected || !document.body.contains(selected)) { bar.hidden = selBox.hidden = true; return; }
    place(selBox, selected);
    selBox.hidden = false;
    var r = selected.getBoundingClientRect();
    bar.innerHTML = '';
    var name = document.createElement('strong');
    name.textContent = selected.getAttribute('data-label') || 'Bloque';
    bar.appendChild(name);
    var acts = (ACTS[kindOf(idOf(selected))] || []).slice();
    if (kindOf(idOf(selected)) !== 'section' && titleOf(selected)) acts.unshift(['title', 'Escribir título']);
    acts.forEach(function (a) {
      if (a[0] === 'title' && !titleOf(selected)) return;
      var b = document.createElement('button');
      b.type = 'button';
      b.textContent = a[1];
      b.setAttribute('data-act', a[0]);
      bar.appendChild(b);
    });
    bar.hidden = false;
    // Arriba del bloque; si eso queda fuera de la vista, dentro del bloque y
    // pegada al borde superior visible (mientras el bloque siga a la vista).
    var h = bar.offsetHeight, top = r.top - h - 6;
    if (top < 4) top = Math.max(4, Math.min(r.top + 6, r.bottom - h - 6));
    bar.style.top = (top + window.scrollY) + 'px';
    bar.style.left = Math.max(6, Math.min(r.left + window.scrollX, window.scrollX + document.documentElement.clientWidth - bar.offsetWidth - 6)) + 'px';
  }
  function select(el, notify) {
    selected = el;
    drawBar();
    if (notify && el) send({ type: 'select', id: idOf(el) });
  }

  bar.addEventListener('click', function (e) {
    var b = e.target.closest('button[data-act]');
    if (!b || !selected) return;
    e.preventDefault();
    e.stopPropagation();
    if (b.getAttribute('data-act') === 'title') { editTitle(selected); return; }
    send({ type: 'action', act: b.getAttribute('data-act'), id: idOf(selected) });
  });

  // ---- títulos escritos sobre la tienda (doble clic o «Escribir título») ----
  function titleOf(block) {
    if (!block) return null;
    var id = idOf(block);
    if (id.indexOf('s:') === 0) return block.querySelector('.sec__title');
    if (id.indexOf('p:') === 0) return block.querySelector('h2');
    if (id.indexOf('f:') === 0) return block.querySelector('h4');
    return null;
  }
  var editing = null;
  function editTitle(block) {
    var t = titleOf(block);
    if (!t || editing) return;
    editing = { el: t, id: idOf(block), before: t.textContent };
    t.contentEditable = 'plaintext-only';
    if (t.contentEditable !== 'plaintext-only') t.contentEditable = 'true';
    t.classList.add('edb-typing');
    t.focus();
    var r = document.createRange(); r.selectNodeContents(t);
    var sel = window.getSelection(); sel.removeAllRanges(); sel.addRange(r);
    bar.hidden = true;
  }
  function endTitle(keep) {
    if (!editing) return;
    var e = editing; editing = null;
    e.el.contentEditable = 'false';
    e.el.classList.remove('edb-typing');
    var v = e.el.textContent.replace(/\s+/g, ' ').trim();
    if (!keep || v === e.before.trim()) { e.el.textContent = e.before; drawBar(); return; }
    send({ type: 'text', id: e.id, value: v });
  }
  document.addEventListener('dblclick', function (e) {
    var b = blockOf(e.target);
    if (b && titleOf(b) && titleOf(b).contains(e.target)) { e.preventDefault(); select(b, true); editTitle(b); }
  }, true);
  document.addEventListener('keydown', function (e) {
    if (!editing) return;
    if (e.key === 'Enter') { e.preventDefault(); endTitle(true); }
    else if (e.key === 'Escape') { e.preventDefault(); endTitle(false); }
  }, true);
  document.addEventListener('focusout', function (e) { if (editing && e.target === editing.el) endTitle(true); }, true);

  // ---- en el editor nada navega: pulsar = elegir ----
  document.addEventListener('click', function (e) {
    if (bar.contains(e.target)) return;
    if (editing && editing.el.contains(e.target)) return; // escribiendo: el clic mueve el cursor
    e.preventDefault();
    e.stopPropagation();
    var b = blockOf(e.target);
    if (b) select(b, true);
  }, true);
  document.addEventListener('submit', function (e) { e.preventDefault(); }, true);
  document.addEventListener('mouseover', function (e) {
    var b = blockOf(e.target);
    if (!b || b === selected) { hoverBox.hidden = true; return; }
    place(hoverBox, b);
    hoverBox.setAttribute('data-label', b.getAttribute('data-label') || '');
    hoverBox.hidden = false;
  });
  document.addEventListener('mouseleave', function () { hoverBox.hidden = true; });

  var scrollT = 0;
  var raf = 0;
  window.addEventListener('scroll', function () {
    hoverBox.hidden = true;
    if (!raf) raf = requestAnimationFrame(function () { raf = 0; if (selected) drawBar(); });
    if (scrollT) return;
    scrollT = setTimeout(function () { scrollT = 0; send({ type: 'scroll', y: window.scrollY }); }, 150);
  }, { passive: true });
  window.addEventListener('resize', drawBar);

  // ---- órdenes del editor ----
  window.addEventListener('message', function (e) {
    if (e.origin !== ORIGIN || e.source !== window.parent) return;
    var m = e.data || {};
    if (m.type === 'select') {
      var el = m.id ? document.querySelector('[data-block="' + String(m.id).replace(/"/g, '') + '"]') : null;
      select(el, false);
      if (el && m.reveal) el.scrollIntoView({ block: 'center', behavior: 'smooth' });
    } else if (m.type === 'scroll') {
      window.scrollTo(0, m.y || 0);
      drawBar();
    }
  });

  // ---- arrastrar y soltar ----
  function ids(list, sel) {
    return Array.prototype.map.call(list.querySelectorAll(':scope > ' + sel), function (n) { return idOf(n); });
  }
  function sortables() {
    if (!window.Sortable) return;
    var common = { animation: 160, delay: 180, delayOnTouchOnly: true, ghostClass: 'edb-ghost', chosenClass: 'edb-chosen',
      filter: '.edb-typing', preventOnFilter: false, // escribiendo un título no se arrastra
      onStart: function () { bar.hidden = selBox.hidden = hoverBox.hidden = true; } };
    var home = document.querySelector('[data-home]');
    if (home) {
      window.Sortable.create(home, Object.assign({}, common, {
        draggable: '.sec-wrap',
        onEnd: function () { send({ type: 'order-home', ids: ids(home, '.sec-wrap') }); }
      }));
    }
    var pbl = document.querySelector('[data-pblocks]');
    if (pbl) {
      window.Sortable.create(pbl, Object.assign({}, common, {
        draggable: '[data-block^="p:"]',
        onEnd: function () { send({ type: 'order-product', ids: ids(pbl, '[data-block^="p:"]') }); }
      }));
    }
    var fgrid = document.querySelector('[data-fgrid]');
    if (fgrid) {
      window.Sortable.create(fgrid, Object.assign({}, common, {
        draggable: '[data-block^="f:"]',
        onEnd: function () { send({ type: 'order-footer', ids: ids(fgrid, '[data-block^="f:"]') }); }
      }));
    }
    var slots = document.querySelectorAll('[data-slot]');
    Array.prototype.forEach.call(slots, function (s) {
      window.Sortable.create(s, Object.assign({}, common, {
        group: 'hdr', draggable: '.hi',
        onEnd: function () {
          var out = { type: 'order-header' };
          Array.prototype.forEach.call(slots, function (x) { out[x.getAttribute('data-slot')] = ids(x, '.hi'); });
          send(out);
        }
      }));
    });
  }

  function ready() {
    sortables();
    send({ type: 'ready', y: window.scrollY, path: location.pathname });
  }
  if (document.readyState === 'complete') ready(); else window.addEventListener('load', ready);
})();
