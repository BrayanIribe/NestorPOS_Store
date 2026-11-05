/* Editor visual de la tienda (gestor › /admin/editor). Ver docs/EDITOR_VISUAL.md.
   - A la derecha la tienda real (iframe, mismo origen, ?_preview=1&_edit=1). El
     puente (static/editor/bridge.js) avisa qué se pulsó o arrastró.
   - A la izquierda el árbol (encabezado y portada, arrastrable también con el dedo)
     y los ajustes de lo elegido.
   - Cada cambio va al BORRADOR (POST /admin/editor/api/draft); «Publicar» lo copia
     a lo que ve el público. Sin diálogos nativos del navegador. */
(function () {
  'use strict';
  var API = '/admin/editor/api/';
  var CSRF = (document.querySelector('meta[name="csrf"]') || {}).content || '';
  var TAB = Math.random().toString(36).slice(2, 10) + Date.now().toString(36);
  var S = { undo: [], redo: [], last: '', restoring: false, st: null, page: 'home', layout: null, home: [], header: null, footer: null, floating: null, slots: false, sel: null, dev: 'desktop', mine: false,
    saveTimer: 0, saving: false, again: false, scrollY: 0, unpublished: false };
  var $ = function (s, r) { return (r || document).querySelector(s); };
  var tree = $('#ev-tree'), props = $('#ev-props'), frame = $('#ev-frame'), wrap = $('#ev-frame-wrap');

  // ---------- utilidades ----------
  function api(path, body) {
    var opt = { method: body === undefined ? 'GET' : 'POST', credentials: 'same-origin',
      headers: { 'X-CSRF': CSRF, Accept: 'application/json' } };
    if (body !== undefined) { opt.headers['Content-Type'] = 'application/json'; opt.body = JSON.stringify(body); }
    return fetch(API + path, opt).then(function (r) {
      return r.json().catch(function () { return {}; }).then(function (j) {
        if (r.status === 409 && j.lock) { lostLock(j.lock); }
        if (!r.ok || j.ok === false) { var e = new Error(j.error || ('Error ' + r.status)); e.status = r.status; throw e; }
        return j;
      });
    });
  }
  function el(tag, a, kids) {
    var n = document.createElement(tag);
    Object.keys(a || {}).forEach(function (k) {
      var v = a[k];
      if (v == null || v === false) return;
      if (k === 'class') n.className = v;
      else if (k === 'text') n.textContent = v;
      else if (k === 'html') n.innerHTML = v;
      else if (k.indexOf('on') === 0) n.addEventListener(k.slice(2), v);
      else if (v === true) n.setAttribute(k, '');
      else n.setAttribute(k, v);
    });
    [].concat(kids || []).forEach(function (c) {
      if (c == null || c === false) return;
      n.appendChild(typeof c === 'string' ? document.createTextNode(c) : c);
    });
    return n;
  }
  function icon(name) { return el('span', { class: 'ev-ic', html: (S.st && S.st.icons && S.st.icons[name]) || '' }); }
  function clone(o) { return JSON.parse(JSON.stringify(o)); }
  function uid(p) { return p + '-' + Math.random().toString(36).slice(2, 6); }
  var toastT = 0;
  function toast(msg, bad) {
    var t = $('#ev-toast');
    t.textContent = msg;
    t.className = 'ev-toast' + (bad ? ' is-bad' : '');
    t.hidden = false;
    clearTimeout(toastT);
    toastT = setTimeout(function () { t.hidden = true; }, 3200);
  }
  function status(msg) { $('#ev-status').textContent = msg; }
  function refreshStatus() {
    refreshUndo();
    if (S.saving) return status('Guardando…');
    status(S.unpublished ? 'Hay cambios sin publicar' : 'Todo publicado');
    $('#ev-publish').disabled = !S.unpublished;
    $('#ev-discard').disabled = !S.unpublished;
  }

  // ---------- modal propio ----------
  function modal(title, body, actions) {
    var box = $('#ev-modal-body');
    box.innerHTML = '';
    box.appendChild(el('h2', { text: title }));
    [].concat(body || []).forEach(function (b) { box.appendChild(typeof b === 'string' ? el('p', { class: 'muted', text: b }) : b); });
    var row = el('div', { class: 'ev-modal__acts' });
    (actions || [{ label: 'Cerrar' }]).forEach(function (a) {
      row.appendChild(el('button', { type: 'button', class: 'btn small' + (a.primary ? ' primary' : '') + (a.danger ? ' danger' : ''), text: a.label,
        onclick: function () { if (!a.keep) closeModal(); if (a.run) a.run(); } }));
    });
    box.appendChild(row);
    $('#ev-modal').hidden = false;
  }
  function closeModal() { $('#ev-modal').hidden = true; }
  $('#ev-modal').addEventListener('click', function (e) { if (e.target.hasAttribute('data-close')) closeModal(); });
  document.addEventListener('keydown', function (e) { if (e.key === 'Escape') closeModal(); });

  // ---------- candado ----------
  function lostLock(l) {
    S.mine = false;
    if (l && l.self) {
      $('#ev-wall-title').textContent = 'Tienes el editor abierto en otro lado';
      $('#ev-wall-text').textContent = 'Lo abriste en otra pestaña o en otro equipo. Para no pisar los cambios sólo uno guarda a la vez. Si tomas el control aquí, el otro deja de guardar.';
    } else {
      $('#ev-wall-title').textContent = 'Otra persona está editando';
      $('#ev-wall-text').textContent = (l && l.holder ? l.holder : 'Alguien') + ' tiene abierto el editor. Para no pisarse los cambios, sólo una persona edita a la vez. Puedes tomar el control: su editor dejará de guardar.';
    }
    $('#ev-wall').hidden = false;
  }
  function lock(take) {
    return api('lock', { tab: TAB, take: !!take }).then(function (j) {
      if (j.lock.mine) { S.mine = true; $('#ev-wall').hidden = true; } else lostLock(j.lock);
      return j.lock.mine;
    });
  }
  $('#ev-take').addEventListener('click', function () { lock(true).then(function (ok) { if (ok) { toast('Ahora tú tienes el editor.'); load(); } }); });
  setInterval(function () { if (S.mine && !document.hidden) lock(false).catch(function () {}); }, 20000);
  document.addEventListener('visibilitychange', function () { if (!document.hidden && S.mine) lock(false).catch(function () {}); });
  window.addEventListener('pagehide', function () {
    try {
      fetch(API + 'unlock', { method: 'POST', keepalive: true, credentials: 'same-origin',
        headers: { 'X-CSRF': CSRF, 'Content-Type': 'application/json' }, body: JSON.stringify({ tab: TAB }) });
    } catch (e) { /* sin red: el candado vence solo en 60 s */ }
  });

  // ---------- guardar el borrador ----------
  function save(now) {
    clearTimeout(S.saveTimer);
    S.saveTimer = setTimeout(doSave, now ? 0 : 450);
  }
  function doSave() {
    if (!S.mine) return;
    if (S.saving) { S.again = true; return; }
    S.saving = true;
    var cur = snapshot();
    if (S.last && cur !== S.last && !S.restoring) {
      S.undo.push(S.last);
      if (S.undo.length > 60) S.undo.shift();
      S.redo = [];
    }
    S.restoring = false;
    refreshStatus();
    api('draft', { tab: TAB, home: S.home, header: S.header, footer: S.footer, floating: S.floating, layout: S.layout }).then(function (j) {
      take(j); S.unpublished = true; S.last = snapshot();
      renderTree();
      reloadFrame();
    }).catch(function (e) { toast(e.message, true); }).then(function () {
      S.saving = false;
      if (S.again) { S.again = false; doSave(); }
      refreshStatus();
    });
  }

  // ---------- deshacer / rehacer (por guardado: teclear seguido es un solo paso) ----------
  function snapshot() { return JSON.stringify({ home: S.home, header: S.header, footer: S.footer, floating: S.floating, layout: S.layout }); }
  function restore(js) { var o = JSON.parse(js); S.home = o.home; S.header = o.header; S.footer = o.footer; S.floating = o.floating; S.layout = o.layout; }
  function undoRedo(from, to) {
    if (!from.length || !S.mine) return;
    to.push(snapshot());
    restore(from.pop());
    S.restoring = true;
    renderTree(); renderProps(); save(true);
  }
  function refreshUndo() { $('#ev-undo').disabled = !S.undo.length; $('#ev-redo').disabled = !S.redo.length; }
  $('#ev-undo').addEventListener('click', function () { undoRedo(S.undo, S.redo); });
  $('#ev-redo').addEventListener('click', function () { undoRedo(S.redo, S.undo); });
  document.addEventListener('keydown', function (e) {
    if (!(e.metaKey || e.ctrlKey) || e.altKey) return;
    var t = e.target, tag = t && t.tagName;
    if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || (t && t.isContentEditable)) return;
    var k = e.key.toLowerCase();
    if (k === 'z' && !e.shiftKey) { e.preventDefault(); undoRedo(S.undo, S.redo); }
    else if ((k === 'z' && e.shiftKey) || k === 'y') { e.preventDefault(); undoRedo(S.redo, S.undo); }
  });

  function take(j) { S.home = j.home; S.header = j.header; S.footer = j.footer; S.floating = j.floating; S.layout = j.layout; S.slots = j.slots; }

  // ---------- vista previa ----------
  function reloadFrame() {
    var path = (S.st && S.st.paths && S.st.paths[S.page]) || '/';
    frame.src = path + (path.indexOf('?') < 0 ? '?' : '&') + '_preview=1&_edit=1&_t=' + Date.now();
  }
  document.querySelectorAll('[data-page]').forEach(function (b) {
    b.addEventListener('click', function () {
      var pg = b.getAttribute('data-page');
      if (pg === 'product' && !(S.st.paths || {}).product) { toast('No hay productos publicados para mostrar una ficha.', true); return; }
      S.page = pg; S.scrollY = 0; S.sel = null;
      document.querySelectorAll('[data-page]').forEach(function (x) { x.classList.toggle('on', x === b); });
      renderTree(); renderProps(); reloadFrame();
    });
  });
  function toFrame(msg) { if (frame.contentWindow) frame.contentWindow.postMessage(msg, location.origin); }
  window.addEventListener('message', function (e) {
    if (e.origin !== location.origin || e.source !== frame.contentWindow) return;
    var m = e.data || {};
    if (m.type === 'ready') {
      if (S.scrollY) toFrame({ type: 'scroll', y: S.scrollY });
      if (S.sel) toFrame({ type: 'select', id: blockId(S.sel) });
    } else if (m.type === 'scroll') {
      S.scrollY = m.y || 0;
    } else if (m.type === 'select') {
      selectBlock(m.id);
      props.scrollIntoView({ behavior: 'smooth', block: 'start' }); // lo pulsado en la tienda: directo a sus ajustes
    } else if (m.type === 'action') {
      selectBlock(m.id);
      blockAction(m.act, m.id);
    } else if (m.type === 'order-home') {
      reorderHome(m.ids.map(function (x) { return x.slice(2); }));
    } else if (m.type === 'text') {
      setTitleFromFrame(m.id, String(m.value || '').trim().slice(0, 80));
    } else if (m.type === 'order-product') {
      editLayout(function (l) {
        var by = {}; l.product.blocks.forEach(function (x) { by[x.id] = x; });
        var seen = {}, out = [];
        m.ids.forEach(function (x) { var k = by[x.slice(2)]; if (k) { out.push(k); seen[k.id] = 1; } });
        l.product.blocks.forEach(function (x) { if (!seen[x.id]) out.push(x); });
        l.product.blocks = out;
      });
      save(true);
    } else if (m.type === 'order-footer') {
      var byId = {};
      S.footer.blocks.forEach(function (b) { byId[b.id] = b; });
      var seen = {}, out = [];
      m.ids.forEach(function (x) { var b = byId[x.slice(2)]; if (b) { out.push(b); seen[b.id] = 1; } });
      S.footer.blocks.forEach(function (b) { if (!seen[b.id]) out.push(b); }); // los vacíos (no pintados) al final
      S.footer = Object.assign({}, S.footer, { custom: true, blocks: out });
      save(true);
    } else if (m.type === 'order-header') {
      reorderHeader({ left: strip(m.left), center: strip(m.center), right: strip(m.right) });
    }
  });
  function setTitleFromFrame(bid, v) {
    if (bid.indexOf('s:') === 0) {
      var i = findSection(bid.slice(2));
      if (i < 0) return;
      S.home[i].settings = S.home[i].settings || {};
      S.home[i].settings.title = v;
    } else if (bid.indexOf('p:') === 0) {
      editLayout(function (l) { l.product.blocks.forEach(function (x) { if (x.id === bid.slice(2)) x.title = v; }); });
    } else if (bid.indexOf('f:') === 0) {
      editFooter(function (f) { f.blocks.forEach(function (x) { if (x.id === bid.slice(2)) x.title = v; }); });
    } else return;
    save(true); renderTree(); renderProps();
  }
  function strip(a) { return (a || []).map(function (x) { return x.slice(2); }); }
  document.querySelectorAll('[data-dev]').forEach(function (b) {
    b.addEventListener('click', function () {
      S.dev = b.getAttribute('data-dev');
      document.querySelectorAll('[data-dev]').forEach(function (x) { x.classList.toggle('on', x === b); });
      wrap.classList.toggle('is-mobile', S.dev === 'mobile');
    });
  });

  // ---------- selección ----------
  function blockId(sel) {
    if (!sel) return '';
    if (sel.kind === 'section') return 's:' + sel.id;
    if (sel.kind === 'hitem') return 'h:' + sel.id;
    if (sel.kind === 'fblock') return 'f:' + sel.id;
    if (sel.kind === 'float') return 'fl:' + sel.id;
    if (sel.kind === 'pblock') return 'p:' + sel.id;
    return sel.kind;
  }
  function selectBlock(bid) {
    if (!bid) return;
    if (bid.indexOf('s:') === 0) S.sel = { kind: 'section', id: bid.slice(2) };
    else if (bid.indexOf('h:') === 0) S.sel = { kind: 'hitem', id: bid.slice(2) };
    else if (bid.indexOf('fl:') === 0) S.sel = { kind: 'float', id: bid.slice(3) };
    else if (bid.indexOf('f:') === 0) S.sel = { kind: 'fblock', id: bid.slice(2) };
    else if (bid.indexOf('p:') === 0) S.sel = { kind: 'pblock', id: bid.slice(2) };
    else S.sel = { kind: bid };
    renderTree();
    renderProps();
  }
  function pick(sel, reveal) {
    S.sel = sel;
    renderTree();
    renderProps();
    toFrame({ type: 'select', id: blockId(sel), reveal: reveal !== false });
  }
  function findSection(id) { for (var i = 0; i < S.home.length; i++) if (S.home[i].id === id) return i; return -1; }
  function findHItem(id) {
    var slots = ['left', 'center', 'right'];
    for (var s = 0; s < 3; s++) {
      var list = S.header[slots[s]] || [];
      for (var i = 0; i < list.length; i++) if (list[i].id === id) return { slot: slots[s], i: i, item: list[i] };
    }
    return null;
  }
  function htype(t) { return (S.st.header_types || []).filter(function (x) { return x.type === t; })[0] || { name: t, icon: 'info' }; }
  function ftype(t) { return (S.st.footer_types || []).filter(function (x) { return x.type === t; })[0] || { name: t, icon: 'info' }; }
  function fltype(t) { return (S.st.float_types || []).filter(function (x) { return x.type === t; })[0] || { name: t, icon: 'info', color: '#111827' }; }
  function findFB(id) { for (var i = 0; i < S.footer.blocks.length; i++) if (S.footer.blocks[i].id === id) return i; return -1; }
  function findFL(id) { for (var i = 0; i < S.floating.buttons.length; i++) if (S.floating.buttons[i].id === id) return i; return -1; }
  // Cambios al pie o a los flotantes: copia + personalizado (lo derivado se vuelve propio).
  function editFooter(fn) { var f = clone(S.footer); f.custom = true; fn(f); S.footer = f; }
  function editLayout(fn) { var l = clone(S.layout); fn(l); S.layout = l; }
  function ptype(t) { return (S.st.product_types || []).filter(function (x) { return x.type === t; })[0] || { name: t, icon: 'info', title: '' }; }
  function editFloats(fn) { var f = clone(S.floating); f.custom = true; fn(f); S.floating = f; }
  function stype(t) { return (S.st.section_types || []).filter(function (x) { return x.type === t; })[0] || { name: t, icon: 'info', fields: [] }; }

  // ---------- acciones sobre bloques ----------
  function blockAction(act, bid) {
    if (bid.indexOf('s:') === 0) {
      var i = findSection(bid.slice(2));
      if (i < 0) return;
      if (act === 'up' && i > 0) { var a = S.home.splice(i, 1)[0]; S.home.splice(i - 1, 0, a); save(true); }
      else if (act === 'down' && i < S.home.length - 1) { var b = S.home.splice(i, 1)[0]; S.home.splice(i + 1, 0, b); save(true); }
      else if (act === 'hide') { S.home[i].enabled = false; save(true); toast('Sección oculta. La puedes volver a mostrar desde la lista.'); }
    }
    renderProps();
    var p = $('#ev-props');
    if (act === 'settings' && p) p.scrollIntoView({ behavior: 'smooth', block: 'start' });
  }
  // Reordenar desde la vista previa: las secciones ocultas no están en la página;
  // conservan su lugar y las visibles se acomodan en los huecos restantes.
  function reorderHome(ids) {
    var visible = {};
    ids.forEach(function (id) { visible[id] = true; });
    var byId = {};
    S.home.forEach(function (s) { byId[s.id] = s; });
    var q = ids.slice();
    S.home = S.home.map(function (s) { return visible[s.id] ? byId[q.shift()] : s; });
    save(true);
  }
  function reorderHeader(o) {
    var all = {};
    ['left', 'center', 'right'].forEach(function (k) { (S.header[k] || []).forEach(function (it) { all[it.id] = it; }); });
    var h = clone(S.header);
    h.custom = true;
    ['left', 'center', 'right'].forEach(function (k) { h[k] = (o[k] || []).map(function (id) { return all[id]; }).filter(Boolean); });
    S.header = h;
    save(true);
  }

  // ---------- árbol ----------
  function row(opts) {
    var r = el('div', { class: 'ev-row' + (opts.on ? ' is-on' : '') + (opts.off ? ' is-off' : ''), 'data-id': opts.id,
      tabindex: '0', role: 'button', onclick: opts.click,
      onkeydown: function (e) { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); opts.click(); } } }, [
      el('span', { class: 'ev-handle', title: 'Arrastrar', 'aria-hidden': 'true' }),
      icon(opts.icon),
      el('span', { class: 'ev-row__txt' }, [el('b', { text: opts.name }), opts.sub ? el('small', { text: opts.sub }) : null]),
      opts.extra || null
    ]);
    return r;
  }
  function renderTree() {
    tree.innerHTML = '';
    // Encabezado
    var hg = el('section', { class: 'ev-group' }, [el('div', { class: 'ev-group__head' }, [el('h3', { text: 'Encabezado' }),
      el('button', { type: 'button', class: 'linkbtn', text: 'Colores', onclick: function () { pick({ kind: 'header' }); } })])]);
    if (!S.slots) {
      hg.appendChild(el('div', { class: 'ev-note' }, [
        el('p', { text: 'Tu plantilla «' + S.st.theme.name + '» trae su propio encabezado. Para acomodarlo arrastrando (izquierda, centro y derecha), personalízalo.' }),
        el('button', { type: 'button', class: 'btn small primary', text: 'Personalizar encabezado', onclick: function () { S.header.custom = true; save(true); } })
      ]));
    } else {
      [['left', 'Izquierda'], ['center', 'Centro'], ['right', 'Derecha']].forEach(function (sl) {
        var list = el('div', { class: 'ev-list ev-list--hdr', 'data-slot': sl[0] });
        (S.header[sl[0]] || []).forEach(function (it) {
          var ty = htype(it.type);
          list.appendChild(row({ id: it.id, icon: ty.icon, name: it.type === 'link' ? (it.label || 'Liga propia') : ty.name,
            sub: ty.required ? 'Obligatorio: se mueve, no se quita' : '', on: S.sel && S.sel.kind === 'hitem' && S.sel.id === it.id,
            click: function () { pick({ kind: 'hitem', id: it.id }); } }));
        });
        hg.appendChild(el('div', { class: 'ev-slot' }, [el('span', { class: 'ev-slot__name', text: sl[1] }), list]));
      });
      hg.appendChild(el('button', { type: 'button', class: 'ev-add', onclick: addHeaderItem }, [icon('plus'), 'Agregar al encabezado']));
    }
    tree.appendChild(hg);
    if (S.page === 'product') tree.appendChild(treeProduct());
    if (S.page === 'listing') tree.appendChild(treeSimple('Catálogo', 'grid', 'Filtros, columnas y aviso', 'listing'));
    if (S.page === 'checkout') tree.appendChild(treeSimple('Checkout', 'cart', 'Títulos, botón y avisos', 'checkout'));
    // Portada
    var pg = el('section', { class: 'ev-group' + (S.page === 'home' ? '' : ' is-hidden') }, [el('div', { class: 'ev-group__head' }, [el('h3', { text: 'Portada' })])]);
    var list = el('div', { class: 'ev-list', 'data-home': '1' });
    S.home.forEach(function (s) {
      var ty = stype(s.type);
      var title = s.settings && typeof s.settings.title === 'string' && s.settings.title ? s.settings.title : '';
      var dev = s.device === 'desktop' ? 'Sólo escritorio' : s.device === 'mobile' ? 'Sólo celular' : '';
      var eye = el('button', { type: 'button', class: 'ev-eye', title: s.enabled ? 'Ocultar' : 'Mostrar',
        onclick: function (e) { e.stopPropagation(); s.enabled = !s.enabled; save(true); } }, s.enabled ? 'Ocultar' : 'Mostrar');
      list.appendChild(row({ id: s.id, icon: ty.icon, name: ty.name, sub: [title, dev, s.enabled ? '' : 'Oculta'].filter(Boolean).join(' · '),
        on: S.sel && S.sel.kind === 'section' && S.sel.id === s.id, off: !s.enabled, extra: eye,
        click: function () { pick({ kind: 'section', id: s.id }); } }));
    });
    pg.appendChild(list);
    pg.appendChild(el('button', { type: 'button', class: 'ev-add', onclick: addSection }, [icon('plus'), 'Agregar sección']));
    tree.appendChild(pg);
    // Pie de página
    var fg = el('section', { class: 'ev-group' }, [el('div', { class: 'ev-group__head' }, [el('h3', { text: 'Pie de página' }),
      el('button', { type: 'button', class: 'linkbtn', text: 'Colores y leyenda', onclick: function () { pick({ kind: 'footer' }); } })])]);
    var flist = el('div', { class: 'ev-list', 'data-footer': '1' });
    S.footer.blocks.forEach(function (b) {
      var ty = ftype(b.type);
      var r = row({ id: b.id, icon: ty.icon, name: b.title || ty.name, sub: b.title ? ty.name : '',
        on: S.sel && S.sel.kind === 'fblock' && S.sel.id === b.id, click: function () { pick({ kind: 'fblock', id: b.id }); } });
      var wrapB = el('div', { class: 'ev-fb', 'data-id': b.id }, [r]);
      if (b.type === 'links') {
        var ll = el('div', { class: 'ev-links', 'data-links': b.id });
        (b.links || []).forEach(function (l, i) {
          ll.appendChild(el('div', { class: 'ev-link', 'data-key': b.id + '|' + i }, [el('span', { class: 'ev-handle' }), el('span', { text: l.label || l.url })]));
        });
        wrapB.appendChild(ll);
      }
      flist.appendChild(wrapB);
    });
    fg.appendChild(flist);
    fg.appendChild(el('button', { type: 'button', class: 'ev-add', onclick: addFooterBlock }, [icon('plus'), 'Agregar al pie']));
    tree.appendChild(fg);
    // Botones flotantes
    var max = S.st.float_max || 3;
    var bg = el('section', { class: 'ev-group' }, [el('div', { class: 'ev-group__head' }, [el('h3', { text: 'Botones flotantes' }),
      el('small', { class: 'muted', text: S.floating.buttons.length + ' de ' + max })])]);
    var bl = el('div', { class: 'ev-list', 'data-floats': '1' });
    S.floating.buttons.forEach(function (b) {
      var ty = fltype(b.type);
      bl.appendChild(row({ id: b.id, icon: ty.icon, name: b.label || ty.label, sub: ty.name + ' · ' + (b.side === 'left' ? 'izquierda' : 'derecha'),
        on: S.sel && S.sel.kind === 'float' && S.sel.id === b.id, click: function () { pick({ kind: 'float', id: b.id }); } }));
    });
    if (!S.floating.buttons.length) bl.appendChild(el('p', { class: 'muted small ev-pad', text: 'Sin botones flotantes.' }));
    bg.appendChild(bl);
    if (S.floating.buttons.length < max) bg.appendChild(el('button', { type: 'button', class: 'ev-add', onclick: addFloat }, [icon('plus'), 'Agregar botón']));
    tree.appendChild(bg);
    sortableTree();
  }
  function treeSimple(title, ic, sub, kind) {
    return el('section', { class: 'ev-group' }, [el('div', { class: 'ev-group__head' }, [el('h3', { text: title })]),
      row({ id: kind, icon: ic, name: title, sub: sub, on: S.sel && S.sel.kind === kind, click: function () { pick({ kind: kind }); } })]);
  }
  function treeProduct() {
    var g = el('section', { class: 'ev-group' }, [el('div', { class: 'ev-group__head' }, [el('h3', { text: 'Ficha de producto' })])]);
    g.appendChild(row({ id: 'pdp', icon: 'bag', name: 'Fotos e información', sub: 'Precio, botón de compra y beneficios (fijo arriba)',
      on: S.sel && S.sel.kind === 'pdp', click: function () { pick({ kind: 'pdp' }); } }));
    var list = el('div', { class: 'ev-list', 'data-pblocks': '1' });
    S.layout.product.blocks.forEach(function (b) {
      var ty = ptype(b.type);
      var eye = el('button', { type: 'button', class: 'ev-eye', onclick: function (e) { e.stopPropagation(); editLayout(function (l) { l.product.blocks.forEach(function (x) { if (x.id === b.id) x.enabled = !x.enabled; }); }); save(true); renderTree(); } }, b.enabled ? 'Ocultar' : 'Mostrar');
      list.appendChild(row({ id: b.id, icon: ty.icon, name: b.title || ty.name, sub: (b.title ? ty.name : '') + (b.enabled ? '' : (b.title ? ' · ' : '') + 'Oculto'),
        on: S.sel && S.sel.kind === 'pblock' && S.sel.id === b.id, off: !b.enabled, extra: eye, click: function () { pick({ kind: 'pblock', id: b.id }); } }));
    });
    g.appendChild(el('span', { class: 'ev-slot__name', text: 'Debajo de la ficha' }));
    g.appendChild(list);
    g.appendChild(el('button', { type: 'button', class: 'ev-add', onclick: function () {
      editLayout(function (l) { l.product.blocks.push({ id: uid('text'), type: 'text', enabled: true, title: 'Información importante', text: 'Escribe aquí lo que tus clientes deben saber.' }); });
      S.sel = { kind: 'pblock', id: S.layout.product.blocks[S.layout.product.blocks.length - 1].id }; save(true); renderTree(); renderProps();
    } }, [icon('plus'), 'Agregar texto']));
    return g;
  }
  function sortableTree() {
    if (!window.Sortable) return;
    var common = { animation: 150, handle: '.ev-row', delay: 160, delayOnTouchOnly: true, ghostClass: 'ev-ghost' };
    var home = tree.querySelector('[data-home]');
    if (home) window.Sortable.create(home, Object.assign({}, common, { onEnd: function () {
      var ids = Array.prototype.map.call(home.children, function (n) { return n.getAttribute('data-id'); });
      var byId = {};
      S.home.forEach(function (s) { byId[s.id] = s; });
      S.home = ids.map(function (id) { return byId[id]; }).filter(Boolean);
      save(true);
    } }));
    var pbl = tree.querySelector('[data-pblocks]');
    if (pbl) window.Sortable.create(pbl, Object.assign({}, common, { onEnd: function () {
      var ids = Array.prototype.map.call(pbl.children, function (n) { return n.getAttribute('data-id'); });
      editLayout(function (l) { var by = {}; l.product.blocks.forEach(function (x) { by[x.id] = x; }); l.product.blocks = ids.map(function (id) { return by[id]; }).filter(Boolean); });
      save(true);
    } }));
    var foot = tree.querySelector('[data-footer]');
    if (foot) window.Sortable.create(foot, Object.assign({}, common, { handle: '.ev-row', draggable: '.ev-fb', onEnd: function () {
      var ids = Array.prototype.map.call(foot.children, function (n) { return n.getAttribute('data-id'); });
      editFooter(function (f) { var by = {}; f.blocks.forEach(function (b) { by[b.id] = b; }); f.blocks = ids.map(function (id) { return by[id]; }).filter(Boolean); });
      save(true);
    } }));
    var lls = tree.querySelectorAll('[data-links]');
    Array.prototype.forEach.call(lls, function (ll) {
      window.Sortable.create(ll, Object.assign({}, common, { handle: '.ev-link', group: 'flinks', onEnd: function () {
        var old = {};
        S.footer.blocks.forEach(function (b) { (b.links || []).forEach(function (l, i) { old[b.id + '|' + i] = l; }); });
        editFooter(function (f) {
          Array.prototype.forEach.call(lls, function (x) {
            var bi = f.blocks.map(function (b) { return b.id; }).indexOf(x.getAttribute('data-links'));
            if (bi >= 0) f.blocks[bi].links = Array.prototype.map.call(x.children, function (n) { return old[n.getAttribute('data-key')]; }).filter(Boolean);
          });
        });
        save(true);
      } }));
    });
    var fls = tree.querySelector('[data-floats]');
    if (fls) window.Sortable.create(fls, Object.assign({}, common, { draggable: '.ev-row', onEnd: function () {
      var ids = Array.prototype.map.call(fls.querySelectorAll('.ev-row'), function (n) { return n.getAttribute('data-id'); });
      editFloats(function (f) { var by = {}; f.buttons.forEach(function (b) { by[b.id] = b; }); f.buttons = ids.map(function (id) { return by[id]; }).filter(Boolean); });
      save(true);
    } }));
    var slots = tree.querySelectorAll('[data-slot]');
    Array.prototype.forEach.call(slots, function (s) {
      window.Sortable.create(s, Object.assign({}, common, { group: 'hdr', onEnd: function () {
        var o = {};
        Array.prototype.forEach.call(slots, function (x) {
          o[x.getAttribute('data-slot')] = Array.prototype.map.call(x.children, function (n) { return n.getAttribute('data-id'); });
        });
        reorderHeader(o);
      } }));
    });
  }

  // ---------- agregar ----------
  function addSection() {
    var grid = el('div', { class: 'ev-cards' });
    (S.st.section_types || []).forEach(function (t) {
      grid.appendChild(el('button', { type: 'button', class: 'ev-card', onclick: function () {
        closeModal();
        var s = { id: uid(t.type), type: t.type, enabled: true, settings: {} };
        (t.fields || []).forEach(function (f) { if (f.default !== undefined) s.settings[f.key] = f.default; });
        var at = S.sel && S.sel.kind === 'section' ? findSection(S.sel.id) + 1 : S.home.length;
        S.home.splice(at, 0, s);
        S.sel = { kind: 'section', id: s.id };
        save(true);
        renderTree(); renderProps();
      } }, [icon(t.icon), el('b', { text: t.name }), el('small', { text: t.description || '' })]));
    });
    modal('Agregar sección', [el('p', { class: 'muted', text: 'Se agrega debajo de la sección elegida (o al final).' }), grid], [{ label: 'Cancelar' }]);
  }
  function addHeaderItem() {
    var used = {};
    ['left', 'center', 'right'].forEach(function (k) { (S.header[k] || []).forEach(function (it) { used[it.type] = true; }); });
    var grid = el('div', { class: 'ev-cards' });
    (S.st.header_types || []).forEach(function (t) {
      if (t.single && used[t.type]) return;
      grid.appendChild(el('button', { type: 'button', class: 'ev-card', onclick: function () {
        closeModal();
        var it = { id: uid(t.type), type: t.type };
        if (t.type === 'link') { it.label = 'Nueva liga'; it.url = '/catalogo'; }
        var h = clone(S.header);
        h.custom = true;
        h.right = (h.right || []).slice();
        var cartAt = h.right.map(function (x) { return x.type; }).indexOf('account');
        if (cartAt < 0) cartAt = h.right.map(function (x) { return x.type; }).indexOf('cart');
        h.right.splice(cartAt < 0 ? h.right.length : cartAt, 0, it);
        S.header = h;
        S.sel = { kind: 'hitem', id: it.id };
        save(true);
        renderTree(); renderProps();
      } }, [icon(t.icon), el('b', { text: t.name })]));
    });
    if (!grid.children.length) grid.appendChild(el('p', { class: 'muted', text: 'Ya está todo en el encabezado.' }));
    modal('Agregar al encabezado', [el('p', { class: 'muted', text: 'Se agrega a la derecha; luego lo arrastras a donde quieras.' }), grid], [{ label: 'Cancelar' }]);
  }

  function addFooterBlock() {
    var used = {};
    S.footer.blocks.forEach(function (b) { used[b.type] = true; });
    var grid = el('div', { class: 'ev-cards' });
    (S.st.footer_types || []).forEach(function (t) {
      if (t.single && used[t.type]) return;
      grid.appendChild(el('button', { type: 'button', class: 'ev-card', onclick: function () {
        closeModal();
        var b = { id: uid(t.type), type: t.type, title: t.title || '' };
        if (t.type === 'links') b.links = [{ label: 'Preguntas frecuentes', url: '/pagina/preguntas-frecuentes' }];
        if (t.type === 'text') b.text = 'Cuéntales a tus clientes quién eres.';
        editFooter(function (f) { f.blocks.push(b); });
        S.sel = { kind: 'fblock', id: b.id };
        save(true); renderTree(); renderProps();
      } }, [icon(t.icon), el('b', { text: t.name })]));
    });
    modal('Agregar al pie de página', [grid], [{ label: 'Cancelar' }]);
  }
  function addFloat() {
    var grid = el('div', { class: 'ev-cards' });
    (S.st.float_types || []).forEach(function (t) {
      grid.appendChild(el('button', { type: 'button', class: 'ev-card', onclick: function () {
        closeModal();
        var b = { id: uid(t.type), type: t.type, label: t.label, side: 'right' };
        editFloats(function (f) { f.buttons.push(b); });
        S.sel = { kind: 'float', id: b.id };
        save(true); renderTree(); renderProps();
      } }, [icon(t.icon), el('b', { text: t.name })]));
    });
    modal('Agregar botón flotante', [el('p', { class: 'muted', text: 'Hasta ' + (S.st.float_max || 3) + ' a la vez. Usan los datos de Tienda › General si no escribes otros.' }), grid], [{ label: 'Cancelar' }]);
  }

  // ---------- ajustes de lo elegido ----------
  function field(label, input, help) {
    return el('label', { class: 'ev-field' }, [el('span', { text: label }), input, help ? el('small', { text: help }) : null]);
  }
  function choiceCards(name, value, opts, onchange) {
    var box = el('div', { class: 'ev-choices', role: 'radiogroup', 'aria-label': name });
    opts.forEach(function (o) {
      box.appendChild(el('button', { type: 'button', role: 'radio', 'aria-checked': String(o.value === value), class: 'ev-choice' + (o.value === value ? ' is-on' : ''),
        onclick: function () { onchange(o.value); } }, [el('b', { text: o.label }), o.help ? el('small', { text: o.help }) : null]));
    });
    return box;
  }
  // Imagen: se elige, se acomoda con el editor de recorte (imged.js) a la medida del
  // campo y se sube ya recortada.
  function imageField(cur, f, onset) {
    var box = el('div', { class: 'ev-img' });
    if (cur) box.appendChild(el('img', { src: cur, alt: '' }));
    var inp = el('input', { type: 'file', accept: 'image/*', 'data-imged': true, 'data-imged-w': String(f.w || 1200), 'data-imged-h': String(f.h || 800),
      'data-imged-hint': 'Medida final ' + (f.w || 1200) + ' × ' + (f.h || 800) + ' px.' });
    if (window.ImgEd) window.ImgEd.attach(inp);
    inp.addEventListener('imged:done', function (e) {
      var fd = new FormData();
      fd.append('file', e.detail);
      status('Subiendo imagen…');
      fetch(API + 'upload', { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF': CSRF }, body: fd })
        .then(function (r) { return r.json(); })
        .then(function (j) { if (!j.ok) throw new Error(j.error || 'No se pudo subir'); onset(j.url); })
        .catch(function (err) { toast(err.message, true); refreshStatus(); });
    });
    var pickBtn = el('label', { class: 'btn small ev-file' }, [cur ? 'Cambiar imagen' : 'Elegir imagen', inp]);
    var row2 = el('div', { class: 'ev-pacts' }, [pickBtn, cur ? el('button', { type: 'button', class: 'btn small', text: 'Quitar', onclick: function () { onset(''); } }) : null]);
    box.appendChild(row2);
    return box;
  }
  function textInput(val, oninput, attrs) {
    var i = el('input', Object.assign({ value: val == null ? '' : String(val) }, attrs || {}));
    i.addEventListener('input', function () { oninput(i.value); save(); });
    return i;
  }
  function renderProps() {
    props.innerHTML = '';
    var sel = S.sel;
    if (!sel) {
      props.appendChild(el('div', { class: 'ev-empty' }, [el('p', { text: 'Pulsa cualquier parte de la tienda (o de la lista) para editarla. Arrastra para reacomodar.' })]));
      return;
    }
    if (sel.kind === 'section') return propsSection(sel.id);
    if (sel.kind === 'hitem') return propsHItem(sel.id);
    if (sel.kind === 'header' || sel.kind === 'announce') return propsHeaderColors(sel.kind);
    if (sel.kind === 'footer') return propsFooter();
    if (sel.kind === 'fblock') return propsFBlock(sel.id);
    if (sel.kind === 'float') return propsFloat(sel.id);
    if (sel.kind === 'pdp') return propsPdp();
    if (sel.kind === 'pblock') return propsPBlock(sel.id);
    if (sel.kind === 'listing') return propsListing();
    if (sel.kind === 'checkout') return propsCheckout();
  }
  function propsSection(id) {
    var i = findSection(id);
    if (i < 0) { S.sel = null; return renderProps(); }
    var s = S.home[i], ty = stype(s.type);
    s.settings = s.settings || {};
    var box = el('div', { class: 'ev-pbox' }, [el('h3', {}, [icon(ty.icon), ty.name]), ty.description ? el('p', { class: 'muted small', text: ty.description }) : null]);
    if (ty.content) box.appendChild(el('p', { class: 'small ev-hint', text: 'El contenido sale de: ' + ty.content }));
    (ty.fields || []).forEach(function (f) {
      var cur = s.settings[f.key] !== undefined ? s.settings[f.key] : f.default;
      var input;
      if (f.type === 'textarea') {
        input = el('textarea', { rows: '5' });
        input.value = cur == null ? '' : String(cur);
        input.addEventListener('input', function () { s.settings[f.key] = input.value; save(); });
      } else if (f.type === 'number') {
        input = textInput(cur, function (v) { var n = parseInt(v, 10); s.settings[f.key] = isNaN(n) ? 0 : n; }, { inputmode: 'numeric' });
      } else if (f.type === 'select') {
        input = choiceCards(f.label, String(cur), f.options.map(function (o) { return { value: o.value, label: o.label }; }), function (v) { s.settings[f.key] = v; save(true); renderProps(); });
      } else if (f.type === 'toggle') {
        input = choiceCards(f.label, cur ? 'si' : 'no', [{ value: 'si', label: 'Sí' }, { value: 'no', label: 'No' }], function (v) { s.settings[f.key] = v === 'si'; save(true); renderProps(); });
      } else if (f.type === 'department' || f.type === 'departments') {
        var multi = f.type === 'departments';
        var sel = el('select', multi ? { multiple: true, size: '6' } : {});
        if (!multi) sel.appendChild(el('option', { value: '', text: 'Elige un departamento' }));
        var chosen = multi ? (Array.isArray(cur) ? cur : []) : [cur];
        (S.st.departments || []).forEach(function (d) {
          var o = el('option', { value: d.uuid, text: d.name });
          if (chosen.indexOf(d.uuid) >= 0) o.selected = true;
          sel.appendChild(o);
        });
        sel.addEventListener('change', function () {
          s.settings[f.key] = multi ? Array.prototype.filter.call(sel.options, function (o) { return o.selected; }).map(function (o) { return o.value; }) : sel.value;
          save(true);
        });
        input = sel;
      } else if (f.type === 'image') {
        input = imageField(cur, f, function (url) { s.settings[f.key] = url; save(true); renderProps(); });
      } else if (f.type === 'link') {
        input = textInput(cur, function (v) { s.settings[f.key] = v; }, { placeholder: '/catalogo o https://…' });
      } else {
        input = textInput(cur, function (v) { s.settings[f.key] = v; });
      }
      box.appendChild(field(f.label, input, f.help));
    });
    box.appendChild(colorPair('Colores de la sección', s.bg, s.fg, '#ffffff', '#1b2230', function (k, v) { s[k] = v; save(true); renderProps(); }));
    box.appendChild(field('Mostrar en', choiceCards('Mostrar en', s.device || '', [
      { value: '', label: 'Ambos' }, { value: 'desktop', label: 'Sólo escritorio' }, { value: 'mobile', label: 'Sólo celular' }],
    function (v) { s.device = v; save(true); renderProps(); renderTree(); })));
    box.appendChild(el('div', { class: 'ev-pacts' }, [
      el('button', { type: 'button', class: 'btn small', text: s.enabled ? 'Ocultar' : 'Mostrar', onclick: function () { s.enabled = !s.enabled; save(true); renderProps(); } }),
      el('button', { type: 'button', class: 'btn small', text: 'Duplicar', onclick: function () {
        var c = clone(s); c.id = uid(s.type); S.home.splice(i + 1, 0, c); S.sel = { kind: 'section', id: c.id }; save(true); renderTree(); renderProps();
      } }),
      el('button', { type: 'button', class: 'btn small danger', text: 'Quitar', onclick: function () {
        modal('¿Quitar «' + stype(s.type).name + '»?', ['La sección sale de la portada. Si sólo quieres esconderla un tiempo, usa «Ocultar».'],
          [{ label: 'Cancelar' }, { label: 'Quitar', danger: true, run: function () { S.home.splice(findSection(id), 1); S.sel = null; save(true); renderTree(); renderProps(); } }]);
      } })
    ]));
    props.appendChild(box);
  }
  function propsHItem(id) {
    var f = findHItem(id);
    if (!f) { S.sel = null; return renderProps(); }
    var it = f.item, ty = htype(it.type);
    var box = el('div', { class: 'ev-pbox' }, [el('h3', {}, [icon(ty.icon), it.type === 'link' ? (it.label || ty.name) : ty.name])]);
    box.appendChild(el('p', { class: 'muted small', text: 'Arrástralo en la tienda o en la lista para cambiarlo de lugar (izquierda, centro o derecha). En celular el encabezado tiene un acomodo fijo; esto vive en el menú.' }));
    if (it.type === 'link') {
      var mut = function () { var h = clone(S.header); h.custom = true; var x = findIn(h, id); return x; };
      box.appendChild(field('Texto', textInput(it.label, function (v) { var x = mut(); x.it.label = v; S.header = x.h; }, { maxlength: '40' })));
      box.appendChild(field('Liga', textInput(it.url, function (v) { var x = mut(); x.it.url = v; S.header = x.h; }, { placeholder: '/catalogo o https://…' }), 'Una página de tu tienda (/ofertas) o una dirección completa.'));
    }
    if (it.type === 'whatsapp') box.appendChild(el('p', { class: 'small ev-hint', text: 'Usa el número de Tienda › General › Contacto.' }));
    if (!ty.required) {
      box.appendChild(el('div', { class: 'ev-pacts' }, [el('button', { type: 'button', class: 'btn small danger', text: 'Quitar del encabezado', onclick: function () {
        var h = clone(S.header); h.custom = true; h[f.slot] = h[f.slot].filter(function (x) { return x.id !== id; }); S.header = h; S.sel = null; save(true); renderTree(); renderProps();
      } })]));
    } else {
      box.appendChild(el('p', { class: 'small ev-hint', text: 'Es obligatorio: se puede mover, no quitar.' }));
    }
    props.appendChild(box);
  }
  function findIn(h, id) {
    var out = null;
    ['left', 'center', 'right'].forEach(function (k) { (h[k] || []).forEach(function (x) { if (x.id === id) out = { h: h, it: x }; }); });
    return out;
  }

  // ---------- colores (con aviso de contraste WCAG AA) ----------
  function lum(hex) {
    var m = /^#?([0-9a-f]{6})$/i.exec(hex || '');
    if (!m) return null;
    var n = parseInt(m[1], 16), c = [(n >> 16) & 255, (n >> 8) & 255, n & 255].map(function (v) {
      v /= 255; return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
    });
    return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2];
  }
  function contrast(a, b) {
    var x = lum(a), y = lum(b);
    if (x == null || y == null) return null;
    return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
  }
  function colorRow(label, value, fallback, onset) {
    var inp = el('input', { type: 'color', value: value || fallback });
    var reset = el('button', { type: 'button', class: 'linkbtn', text: value ? 'Usar el del estilo' : 'Del estilo', disabled: !value,
      onclick: function () { onset(''); } });
    inp.addEventListener('change', function () { onset(inp.value.toLowerCase()); });
    return el('div', { class: 'ev-color' }, [el('span', { text: label }), inp, reset]);
  }
  function propsHeaderColors(kind) {
    var h = S.header, bar = kind === 'announce';
    var bg = bar ? h.bar_bg : h.bg, fg = bar ? h.bar_fg : h.fg;
    var box = el('div', { class: 'ev-pbox' }, [el('h3', { text: bar ? 'Franja de anuncios' : 'Encabezado' }),
      el('p', { class: 'muted small', text: bar ? 'Los mensajes se editan en Tienda › General. Aquí, sus colores.' : 'Colores del encabezado. Vacío = los del estilo elegido en Apariencia.' })]);
    function set(k, v) { var x = clone(S.header); x[k] = v; S.header = x; save(true); renderProps(); }
    box.appendChild(colorRow('Fondo', bg, bar ? '#1f2937' : '#ffffff', function (v) { set(bar ? 'bar_bg' : 'bg', v); }));
    box.appendChild(colorRow('Texto', fg, bar ? '#ffffff' : '#1f2937', function (v) { set(bar ? 'bar_fg' : 'fg', v); }));
    if (bg && fg) {
      var c = contrast(bg, fg);
      if (c !== null && c < 4.5) {
        var better = contrast(bg, '#ffffff') >= contrast(bg, '#111827') ? '#ffffff' : '#111827';
        box.appendChild(el('div', { class: 'ev-warn' }, [el('p', { text: 'El texto casi no se lee sobre ese fondo (contraste ' + c.toFixed(1) + ':1; lo mínimo recomendado es 4.5:1).' }),
          el('button', { type: 'button', class: 'btn small', text: 'Usar texto ' + (better === '#ffffff' ? 'blanco' : 'oscuro'), onclick: function () { set(bar ? 'bar_fg' : 'fg', better); } })]));
      }
    }
    if (!bar) box.appendChild(el('button', { type: 'button', class: 'linkbtn', text: 'Colores de la franja de anuncios', onclick: function () { pick({ kind: 'announce' }); } }));
    props.appendChild(box);
  }

  // Fondo + texto con aviso de contraste. onset(k, v): k = 'bg' | 'fg'.
  function colorPair(title, bg, fg, defBg, defFg, onset) {
    var box = el('div', { class: 'ev-cpair' }, [el('span', { class: 'ev-cpair__t', text: title })]);
    box.appendChild(colorRow('Fondo', bg, defBg, function (v) { onset('bg', v); }));
    var auto = bg ? (contrast(bg, '#ffffff') >= contrast(bg, '#111827') ? '#ffffff' : '#111827') : defFg;
    box.appendChild(colorRow('Texto', fg, auto, function (v) { onset('fg', v); }));
    var c = bg && fg ? contrast(bg, fg) : null;
    if (c !== null && c < 4.5) {
      var better = contrast(bg, '#ffffff') >= contrast(bg, '#111827') ? '#ffffff' : '#111827';
      box.appendChild(el('div', { class: 'ev-warn' }, [el('p', { text: 'El texto casi no se lee sobre ese fondo (contraste ' + c.toFixed(1) + ':1; lo mínimo recomendado es 4.5:1).' }),
        el('button', { type: 'button', class: 'btn small', text: 'Usar texto ' + (better === '#ffffff' ? 'blanco' : 'oscuro'), onclick: function () { onset('fg', better); } })]));
    } else if (bg && !fg) {
      box.appendChild(el('p', { class: 'small muted', text: 'El texto se pone solo en blanco u oscuro, el que se lea mejor.' }));
    }
    return box;
  }
  function propsFooter() {
    var f = S.footer;
    var box = el('div', { class: 'ev-pbox' }, [el('h3', { text: 'Pie de página' }), el('p', { class: 'muted small', text: 'Vacío = los colores de tu plantilla (el color secundario).' })]);
    function set(k, v) { var x = clone(S.footer); x[k] = v; S.footer = x; save(true); renderProps(); }
    box.appendChild(colorPair('Colores', f.bg, f.fg, '#1f2937', '#ffffff', function (k, v) { set(k, v); }));
    box.appendChild(colorRow('Ligas', f.link, '#ffffff', function (v) { set('link', v); }));
    box.appendChild(field('Formas de pago al final', choiceCards('Formas de pago', f.show_payments ? 'si' : 'no',
      [{ value: 'si', label: 'Mostrar' }, { value: 'no', label: 'Ocultar' }], function (v) { set('show_payments', v === 'si'); })));
    box.appendChild(field('Leyenda legal', textInput(f.legal, function (v) { S.footer = Object.assign({}, S.footer, { legal: v }); }, { maxlength: '200', placeholder: 'Precios sujetos a cambio sin previo aviso.' }),
      'Va después de «© ' + new Date().getFullYear() + ' ' + (S.st.store_name || '') + '».'));
    props.appendChild(box);
  }
  function propsFBlock(id) {
    var i = findFB(id);
    if (i < 0) { S.sel = null; return renderProps(); }
    var b = S.footer.blocks[i], ty = ftype(b.type);
    var box = el('div', { class: 'ev-pbox' }, [el('h3', {}, [icon(ty.icon), ty.name])]);
    function mut(fn) { editFooter(function (f) { fn(f.blocks[findFBIn(f, id)]); }); }
    if (b.type !== 'brand') box.appendChild(field('Título', textInput(b.title, function (v) { mut(function (x) { x.title = v; }); }, { maxlength: '40' })));
    if (b.type === 'brand') box.appendChild(el('p', { class: 'small ev-hint', text: 'Logo, dirección, horario y redes salen de Tienda › General.' }));
    if (b.type === 'pages') box.appendChild(el('p', { class: 'small ev-hint', text: 'Lista las páginas marcadas «en el pie» de Tienda › Páginas.' }));
    if (b.type === 'contact') box.appendChild(el('p', { class: 'small ev-hint', text: 'Teléfono, WhatsApp y correo de Tienda › General.' }));
    if (b.type === 'social') box.appendChild(el('p', { class: 'small ev-hint', text: 'Las redes de Tienda › General.' }));
    if (b.type === 'text') {
      var ta = el('textarea', { rows: '5', maxlength: '600' });
      ta.value = b.text || '';
      ta.addEventListener('input', function () { mut(function (x) { x.text = ta.value; }); save(); });
      box.appendChild(field('Texto', ta, 'Acepta **negritas** y ligas.'));
    }
    if (b.type === 'links') {
      var list = el('div', { class: 'ev-linked' });
      (b.links || []).forEach(function (l, li) {
        list.appendChild(el('div', { class: 'ev-linkrow' }, [
          textInput(l.label, function (v) { mut(function (x) { x.links[li].label = v; }); }, { placeholder: 'Texto', maxlength: '40' }),
          textInput(l.url, function (v) { mut(function (x) { x.links[li].url = v; }); }, { placeholder: '/pagina/… o https://…' }),
          el('button', { type: 'button', class: 'ev-x', title: 'Quitar liga', onclick: function () { mut(function (x) { x.links.splice(li, 1); }); save(true); renderTree(); renderProps(); } }, 'Quitar')
        ]));
      });
      box.appendChild(field('Ligas', list, 'Arrástralas en la lista de la izquierda, también a otra columna.'));
      if ((b.links || []).length < 8) box.appendChild(el('button', { type: 'button', class: 'btn small', text: 'Agregar liga', onclick: function () {
        mut(function (x) { x.links = (x.links || []).concat([{ label: 'Nueva liga', url: '/catalogo' }]); }); save(true); renderTree(); renderProps();
      } }));
    }
    box.appendChild(el('div', { class: 'ev-pacts' }, [el('button', { type: 'button', class: 'btn small danger', text: 'Quitar del pie', onclick: function () {
      editFooter(function (f) { f.blocks.splice(findFBIn(f, id), 1); }); S.sel = null; save(true); renderTree(); renderProps();
    } })]));
    props.appendChild(box);
  }
  function findFBIn(f, id) { for (var i = 0; i < f.blocks.length; i++) if (f.blocks[i].id === id) return i; return -1; }
  function propsFloat(id) {
    var i = findFL(id);
    if (i < 0) { S.sel = null; return renderProps(); }
    var b = S.floating.buttons[i], ty = fltype(b.type), c = S.st.contact || {};
    var box = el('div', { class: 'ev-pbox' }, [el('h3', {}, [icon(ty.icon), 'Botón: ' + ty.name])]);
    function mut(fn, now) { editFloats(function (f) { var j = -1; f.buttons.forEach(function (x, k) { if (x.id === id) j = k; }); fn(f.buttons[j]); }); save(now); if (now) { renderTree(); renderProps(); } }
    box.appendChild(field('Texto del botón', textInput(b.label, function (v) { mut(function (x) { x.label = v; }); }, { maxlength: '30' })));
    var val = { whatsapp: ['Número de WhatsApp', c.whatsapp, 'Vacío = el de Contacto'], phone: ['Teléfono', c.phone || c.whatsapp, 'Vacío = el de Contacto'],
      email: ['Correo', c.email, 'Vacío = el de Contacto'], location: ['Liga del mapa', c.map_url || '/sucursales', 'Vacío = tu mapa o la página de sucursales'],
      link: ['Liga', '', 'Una página de tu tienda o una dirección completa'], messenger: ['Liga de Messenger', 'https://m.me/tu.pagina', 'Vacío = se arma con tu Facebook'],
      instagram: ['Liga de Instagram', c.instagram, 'Vacío = la de Redes'] }[b.type];
    if (val) box.appendChild(field(val[0], textInput(b.value, function (v) { mut(function (x) { x.value = v; }); }, { placeholder: val[1] || '' }), val[2]));
    if (b.type === 'whatsapp') box.appendChild(field('Mensaje inicial', textInput(b.message, function (v) { mut(function (x) { x.message = v; }); }, { maxlength: '200', placeholder: 'Hola, tengo una pregunta' }),
      'En la ficha de un producto se agrega su nombre.'));
    box.appendChild(field('Cómo se ve', choiceCards('Cómo se ve', b.icon_only ? 'icono' : 'texto', [{ value: 'texto', label: 'Ícono y texto' }, { value: 'icono', label: 'Sólo ícono' }],
      function (v) { mut(function (x) { x.icon_only = v === 'icono'; }, true); })));
    box.appendChild(field('Lado', choiceCards('Lado', b.side === 'left' ? 'left' : 'right', [{ value: 'left', label: 'Izquierda' }, { value: 'right', label: 'Derecha' }],
      function (v) { mut(function (x) { x.side = v; }, true); })));
    box.appendChild(field('En qué páginas', choiceCards('Páginas', b.pages || '', [{ value: '', label: 'Todas' }, { value: 'home', label: 'Sólo la portada' }, { value: 'no_checkout', label: 'Todas menos carrito y pago' }],
      function (v) { mut(function (x) { x.pages = v; }, true); })));
    box.appendChild(field('Mostrar en', choiceCards('Mostrar en', b.device || '', [{ value: '', label: 'Ambos' }, { value: 'desktop', label: 'Sólo escritorio' }, { value: 'mobile', label: 'Sólo celular' }],
      function (v) { mut(function (x) { x.device = v; }, true); })));
    box.appendChild(colorRow('Color', b.color, ty.color, function (v) { mut(function (x) { x.color = v; }, true); }));
    box.appendChild(el('div', { class: 'ev-pacts' }, [el('button', { type: 'button', class: 'btn small danger', text: 'Quitar botón', onclick: function () {
      editFloats(function (f) { f.buttons = f.buttons.filter(function (x) { return x.id !== id; }); }); S.sel = null; save(true); renderTree(); renderProps();
    } })]));
    props.appendChild(box);
  }

  function lset(path, v, now) { editLayout(function (l) { var o = l; for (var i = 0; i < path.length - 1; i++) o = o[path[i]]; o[path[path.length - 1]] = v; }); save(now); if (now) { renderTree(); renderProps(); } }
  function propsPdp() {
    var p = S.layout.product;
    var box = el('div', { class: 'ev-pbox' }, [el('h3', {}, [icon('bag'), 'Fotos e información']),
      el('p', { class: 'muted small', text: 'El nombre, el precio y el botón de compra siempre están. Aquí acomodas lo demás.' })]);
    box.appendChild(field('Fotos', choiceCards('Fotos', p.gallery_right ? 'r' : 'l', [{ value: 'l', label: 'A la izquierda' }, { value: 'r', label: 'A la derecha' }],
      function (v) { lset(['product', 'gallery_right'], v === 'r', true); })));
    box.appendChild(field('Beneficios', choiceCards('Beneficios', p.hide_perks ? 'no' : 'si', [{ value: 'si', label: 'Mostrar', help: 'Recoge en tienda, envío, factura' }, { value: 'no', label: 'Ocultar' }],
      function (v) { lset(['product', 'hide_perks'], v === 'no', true); })));
    box.appendChild(field('«Pregúntanos por WhatsApp»', choiceCards('Pregúntanos', p.hide_ask ? 'no' : 'si', [{ value: 'si', label: 'Mostrar' }, { value: 'no', label: 'Ocultar' }],
      function (v) { lset(['product', 'hide_ask'], v === 'no', true); })));
    box.appendChild(field('Aviso bajo el precio', textInput(p.notice, function (v) { lset(['product', 'notice'], v); }, { maxlength: '160', placeholder: 'Ej.: Precio en línea; en tienda puede variar.' }), 'Vacío = sin aviso.'));
    props.appendChild(box);
  }
  function propsPBlock(id) {
    var bl = S.layout.product.blocks, i = -1;
    bl.forEach(function (x, k) { if (x.id === id) i = k; });
    if (i < 0) { S.sel = null; return renderProps(); }
    var b = bl[i], ty = ptype(b.type);
    function setB(k, v, now) { editLayout(function (l) { l.product.blocks.forEach(function (x) { if (x.id === id) x[k] = v; }); }); save(now); if (now) { renderTree(); renderProps(); } }
    var box = el('div', { class: 'ev-pbox' }, [el('h3', {}, [icon(ty.icon), ty.name])]);
    box.appendChild(field('Título', textInput(b.title, function (v) { setB('title', v); }, { maxlength: '60', placeholder: ty.title })));
    if (b.type === 'text') {
      var ta = el('textarea', { rows: '6', maxlength: '2000' }); ta.value = b.text || '';
      ta.addEventListener('input', function () { setB('text', ta.value); });
      box.appendChild(field('Texto', ta, 'Sale en todas las fichas. Acepta **negritas** y ligas.'));
    }
    if (b.type === 'related') box.appendChild(field('Cuántos productos', choiceCards('Cuántos', String(b.limit || 10), ['4', '6', '8', '10', '12'].map(function (n) { return { value: n, label: n }; }),
      function (v) { setB('limit', parseInt(v, 10), true); })));
    if (b.type === 'description') box.appendChild(el('p', { class: 'small ev-hint', text: 'La descripción viene del catálogo (Catálogo › producto).' }));
    if (b.type === 'reviews') box.appendChild(el('p', { class: 'small ev-hint', text: 'Sale sólo si el producto tiene opiniones publicadas.' }));
    var acts = [el('button', { type: 'button', class: 'btn small', text: b.enabled ? 'Ocultar' : 'Mostrar', onclick: function () { setB('enabled', !b.enabled, true); } })];
    if (b.type === 'text') acts.push(el('button', { type: 'button', class: 'btn small danger', text: 'Quitar', onclick: function () {
      editLayout(function (l) { l.product.blocks = l.product.blocks.filter(function (x) { return x.id !== id; }); }); S.sel = null; save(true); renderTree(); renderProps();
    } }));
    box.appendChild(el('div', { class: 'ev-pacts' }, acts));
    props.appendChild(box);
  }
  function propsListing() {
    var l = S.layout.listing;
    var box = el('div', { class: 'ev-pbox' }, [el('h3', {}, [icon('grid'), 'Catálogo']),
      el('p', { class: 'muted small', text: 'Aplica al catálogo, los departamentos, las ofertas y la búsqueda.' })]);
    box.appendChild(field('Filtros', choiceCards('Filtros', l.filters_right ? 'r' : 'l', [{ value: 'l', label: 'A la izquierda' }, { value: 'r', label: 'A la derecha' }],
      function (v) { lset(['listing', 'filters_right'], v === 'r', true); })));
    box.appendChild(field('Productos por renglón (escritorio)', choiceCards('Columnas', String(l.columns || 4), ['3', '4', '5'].map(function (n) { return { value: n, label: n }; }),
      function (v) { lset(['listing', 'columns'], parseInt(v, 10), true); }), 'En celular siempre son 2.'));
    box.appendChild(field('Aviso arriba de los productos', textInput(l.notice, function (v) { lset(['listing', 'notice'], v); }, { maxlength: '200', placeholder: 'Ej.: Envío gratis desde $500' }), 'Vacío = sin aviso.'));
    props.appendChild(box);
  }
  function propsCheckout() {
    var c = S.layout.checkout;
    var box = el('div', { class: 'ev-pbox' }, [el('h3', {}, [icon('cart'), 'Checkout']),
      el('p', { class: 'muted small', text: 'Sólo los textos: los pasos, las formas de pago y las reglas no cambian. Vacío = el texto de siempre.' })]);
    [['title', 'Título de la página', 'Confirmar pedido', 60], ['step1', 'Paso 1', '¿Cómo quieres recibirlo?', 60], ['step2', 'Paso 2', 'Tus datos', 60],
      ['step3', 'Paso 3', '¿Cómo pagas?', 60], ['button', 'Botón', 'Confirmar pedido', 40]].forEach(function (f) {
      box.appendChild(field(f[1], textInput(c[f[0]], function (v) { lset(['checkout', f[0]], v); }, { maxlength: String(f[3]), placeholder: f[2] })));
    });
    box.appendChild(field('Aviso arriba', textInput(c.notice, function (v) { lset(['checkout', 'notice'], v); }, { maxlength: '300', placeholder: 'Ej.: Los pedidos después de las 6 pm se entregan al día siguiente.' })));
    box.appendChild(field('Nota de envío a domicilio', textInput(S.layout.delivery_note, function (v) { lset(['delivery_note'], v); }, { maxlength: '300' }), 'Sale en el paso 1 al elegir envío.'));
    box.appendChild(field('Nota al confirmar', textInput(S.layout.confirmation_note, function (v) { lset(['confirmation_note'], v); }, { maxlength: '300' }), 'Sale en la página de «¡Gracias!».'));
    props.appendChild(box);
  }

  // ---------- barra superior ----------
  $('#ev-publish').addEventListener('click', function () {
    api('publish', { tab: TAB }).then(function (j) {
      S.unpublished = false; S.st.versions = j.versions; refreshStatus();
      toast('Publicado. Tus clientes ya ven los cambios (versión ' + j.version + ').');
    }).catch(function (e) { toast(e.message, true); });
  });
  $('#ev-discard').addEventListener('click', function () {
    modal('¿Descartar los cambios?', ['El borrador regresa a lo que está publicado. Esto no se puede deshacer.'], [{ label: 'Cancelar' },
      { label: 'Descartar', danger: true, run: function () { api('discard', { tab: TAB }).then(function () { toast('Cambios descartados.'); load(); }).catch(function (e) { toast(e.message, true); }); } }]);
  });
  $('#ev-hist').addEventListener('click', function () {
    var vs = S.st.versions || [];
    var list = el('div', { class: 'ev-hist' });
    if (!vs.length) list.appendChild(el('p', { class: 'muted', text: 'Todavía no hay publicaciones desde el editor.' }));
    vs.forEach(function (v, i) {
      list.appendChild(el('div', { class: 'ev-hist__row' }, [el('span', {}, [el('b', { text: 'Versión ' + v.version + (i === 0 ? ' (la actual)' : '') }), el('small', { text: v.at + ' · ' + (v.by || '') })]),
        i === 0 ? null : el('button', { type: 'button', class: 'btn small', text: 'Pasar al borrador', onclick: function () {
          api('restore', { tab: TAB, id: v.id }).then(function () { closeModal(); toast('La versión ' + v.version + ' está en el borrador. Revísala y publica.'); load(); }).catch(function (e) { toast(e.message, true); });
        } })]));
    });
    modal('Historial de publicaciones', [el('p', { class: 'muted', text: 'Se guardan las últimas 20. Una versión anterior regresa al borrador; nadie la ve hasta que publiques.' }), list]);
  });
  $('#ev-vista').addEventListener('click', function () {
    api('vista', {}).then(function (j) {
      var inp = el('input', { value: j.url, readonly: true, class: 'ev-url' });
      modal('Liga de vista previa', ['Quien la abra verá tu tienda con los cambios sin publicar, sin poder editar. Vence el ' + j.expires + '.', inp],
        [{ label: 'Cerrar' }, { label: 'Copiar liga', primary: true, keep: true, run: function () {
          inp.select();
          (navigator.clipboard ? navigator.clipboard.writeText(j.url) : Promise.reject()).then(function () { toast('Liga copiada.'); }).catch(function () { toast('Selecciona la liga y cópiala.'); });
        } }]);
    }).catch(function (e) { toast(e.message, true); });
  });

  // ---------- arranque ----------
  function load() {
    return api('state?tab=' + TAB).then(function (st) {
      S.st = st; take(st); S.unpublished = st.has_unpublished; S.last = snapshot(); S.undo = []; S.redo = [];
      if (S.sel && S.sel.kind === 'section' && findSection(S.sel.id) < 0) S.sel = null;
      renderTree(); renderProps(); refreshStatus(); reloadFrame();
    }).catch(function (e) { status('No se pudo cargar'); toast(e.message, true); });
  }
  lock(false).then(load).catch(function (e) { toast(e.message, true); load(); });
})();
