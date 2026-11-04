/* Editor visual de la tienda. Edita el BORRADOR (PUT /_editor/api/draft) con guardado
   automático y vista previa en vivo; "Publicar" lo copia a lo que ve el público.
   Los formularios de secciones se generan del esquema que manda el servidor
   (theme.SectionTypes): agregar un ajuste no requiere tocar este archivo. */
(function () {
  'use strict';
  var S = { st: null, d: null, tab: 'plantilla', timer: null, saving: false, again: false, open: {} };
  var panel = document.getElementById('ed-panel');
  var frame = document.getElementById('ed-frame');

  // ---------- utilidades ----------
  function api(path, opts) {
    opts = opts || {};
    var headers = { 'X-Editor': '1', Accept: 'application/json' };
    var body = opts.body;
    if (opts.json !== undefined) { headers['Content-Type'] = 'application/json'; body = JSON.stringify(opts.json); }
    return fetch('/_editor/api' + path, { method: opts.method || 'GET', headers: headers, body: body, credentials: 'same-origin' })
      .then(function (r) {
        return r.json().catch(function () { return {}; }).then(function (j) {
          if (!r.ok || j.ok === false) throw new Error(j.error || ('HTTP ' + r.status));
          return j;
        });
      });
  }
  function el(tag, a, kids) {
    var n = document.createElement(tag);
    a = a || {};
    Object.keys(a).forEach(function (k) {
      var v = a[k];
      if (k === 'class') n.className = v;
      else if (k === 'text') n.textContent = v;
      else if (k === 'html') n.innerHTML = v;
      else if (k === 'on') Object.keys(v).forEach(function (ev) { n.addEventListener(ev, v[ev]); });
      else if (k === 'style') n.setAttribute('style', v);
      else if (v === true) n.setAttribute(k, '');
      else if (v !== false && v != null) n.setAttribute(k, v);
    });
    [].concat(kids || []).forEach(function (c) {
      if (c == null || c === false) return;
      n.appendChild(typeof c === 'string' ? document.createTextNode(c) : c);
    });
    return n;
  }
  function toast(msg) {
    var t = document.getElementById('ed-toast');
    t.textContent = msg; t.hidden = false;
    clearTimeout(toast.t); toast.t = setTimeout(function () { t.hidden = true; }, 2600);
  }
  function status(msg, cls) {
    var s = document.getElementById('ed-status');
    s.textContent = msg; s.className = 'ed-status ' + (cls || '');
  }
  function clone(o) { return JSON.parse(JSON.stringify(o)); }
  // Íconos de trazo (mismo estilo que la tienda). Nunca glifos de texto ni emojis.
  var ICONS = { up: 'm6 15 6-6 6 6', down: 'm6 9 6 6 6-6', x: 'M6 6l12 12M18 6 6 18' };
  function icon(name) {
    var b = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    b.setAttribute('viewBox', '0 0 24 24'); b.setAttribute('class', 'ib-ic'); b.setAttribute('aria-hidden', 'true');
    var p = document.createElementNS('http://www.w3.org/2000/svg', 'path'); p.setAttribute('d', ICONS[name]);
    b.appendChild(p); return b;
  }
  // Diálogo de confirmación DENTRO del editor (nunca window.confirm): devuelve una promesa.
  function ask(title, message, okLabel) {
    return new Promise(function (resolve) {
      var close = function (v) { wrap.remove(); resolve(v); };
      var ok = el('button', { class: 'ed-btn ed-btn--primary', type: 'button', text: okLabel || 'Aceptar', on: { click: function () { close(true); } } });
      var wrap = el('div', { class: 'ed-modal', role: 'dialog', 'aria-modal': 'true' }, [
        el('div', { class: 'ed-modal__scrim', on: { click: function () { close(false); } } }),
        el('div', { class: 'ed-modal__box' }, [el('h3', { text: title }), el('p', { text: message }),
          el('div', { class: 'ed-modal__actions' }, [el('button', { class: 'ed-btn ed-btn--ghost', type: 'button', text: 'Cancelar', on: { click: function () { close(false); } } }), ok])])
      ]);
      wrap.addEventListener('keydown', function (e) { if (e.key === 'Escape') close(false); });
      document.body.appendChild(wrap); ok.focus();
    });
  }
  // Captura numérica en texto (nunca type=number: acepta e/+/-, cambia con la rueda del
  // ratón y devuelve vacío si no le cuadra). Filtra conservando el cursor.
  function filterNumeric(input, decimals) {
    var pos = input.selectionStart, before = input.value;
    var clean = before.replace(',', '.').replace(decimals ? /[^\d.]/g : /\D/g, '');
    if (decimals) { var i = clean.indexOf('.'); if (i >= 0) clean = clean.slice(0, i + 1) + clean.slice(i + 1).replace(/\./g, ''); }
    if (clean !== before) { input.value = clean; var d = before.length - clean.length; input.setSelectionRange(Math.max(0, pos - d), Math.max(0, pos - d)); }
    return clean;
  }
  function pesos(c) { return c ? (c / 100).toFixed(2).replace(/\.00$/, '') : ''; }
  function cents(v) { var f = parseFloat(String(v).replace(/[^\d.]/g, '')); return isNaN(f) ? 0 : Math.round(f * 100); }
  function themeOf(id) { return S.st.themes.filter(function (t) { return t.id === id; })[0] || S.st.themes[0]; }
  function sectionType(t) { return S.st.section_types.filter(function (x) { return x.type === t; })[0]; }
  function home() {
    // El inicio del comercio; si nunca lo tocó, se materializa el de la plantilla al
    // primer cambio (así "Restablecer" vuelve a dejarlo vacío = sigue a la plantilla).
    if (!S.d.home || !S.d.home.length) S.d.home = clone(themeOf(S.d.theme).home || []);
    return S.d.home;
  }

  // ---------- guardado y vista previa ----------
  function changed(rerender) {
    status('Guardando…');
    clearTimeout(S.timer);
    S.timer = setTimeout(save, 450);
    if (rerender) render();
  }
  function save() {
    if (S.saving) { S.again = true; return; }
    S.saving = true;
    api('/draft', { method: 'PUT', json: S.d }).then(function () {
      S.saving = false;
      status('Cambios guardados · sin publicar', 'is-dirty');
      document.getElementById('ed-publish').disabled = false;
      reload();
      if (S.again) { S.again = false; save(); }
    }).catch(function (e) { S.saving = false; status('No se pudo guardar: ' + e.message, 'is-dirty'); });
  }
  function reload() {
    try { frame.contentWindow.location.reload(); } catch (e) { frame.src = '/?_preview=1'; }
  }

  // ---------- controles ----------
  function field(label, control, help) {
    return el('div', { class: 'f' }, [label ? el('label', { text: label }) : null, control, help ? el('p', { class: 'help', text: help }) : null]);
  }
  function text(obj, key, label, opts) {
    opts = opts || {};
    var i = el(opts.area ? 'textarea' : 'input', { type: 'text', inputmode: opts.num ? 'numeric' : null, placeholder: opts.ph || '', class: opts.area ? 'inp' : null, rows: opts.rows || null });
    i.value = obj[key] == null ? '' : obj[key];
    i.addEventListener('input', function () { obj[key] = opts.num ? (parseInt(filterNumeric(i, false), 10) || 0) : i.value; changed(); });
    return label === null ? i : field(label, i, opts.help);
  }
  function money(obj, key, label, help) {
    var i = el('input', { type: 'text', inputmode: 'decimal', placeholder: '0' });
    i.value = pesos(obj[key]);
    i.addEventListener('input', function () { obj[key] = cents(filterNumeric(i, true)); changed(); });
    return field(label, i, help);
  }
  function toggle(obj, key, label, help, rerender) {
    var i = el('input', { type: 'checkbox' });
    i.checked = !!obj[key];
    i.addEventListener('change', function () { obj[key] = i.checked; changed(rerender); });
    return el('label', { class: 'tog' }, [el('span', {}, [label, help ? el('small', { text: help }) : null]), el('span', { class: 'sw' }, [i, el('i')])]);
  }
  function select(obj, key, label, options, help, rerender) {
    var s = el('select');
    options.forEach(function (o) { var op = el('option', { value: o.value, text: o.label }); if (String(obj[key] == null ? '' : obj[key]) === String(o.value)) op.selected = true; s.appendChild(op); });
    s.addEventListener('change', function () { obj[key] = /^\d+$/.test(s.value) && typeof obj[key] === 'number' ? parseInt(s.value, 10) : s.value; changed(rerender); });
    return label === null ? s : field(label, s, help);
  }
  function seg(obj, key, options) {
    var box = el('div', { class: 'seg' });
    options.forEach(function (o) {
      box.appendChild(el('button', { type: 'button', class: (obj[key] || '') === o.value ? 'is-on' : '', text: o.label, on: { click: function () { obj[key] = o.value; changed(true); } } }));
    });
    return box;
  }
  function upload(kind, cb) {
    var f = el('input', { type: 'file', accept: 'image/png,image/jpeg,image/webp' });
    f.addEventListener('change', function () {
      if (!f.files[0]) return;
      var fd = new FormData(); fd.append('file', f.files[0]); fd.append('kind', kind);
      status('Subiendo imagen…');
      api('/assets', { method: 'POST', body: fd }).then(function (j) { cb(j.url); toast('Imagen lista'); })
        .catch(function (e) { status(''); toast('No se pudo subir: ' + e.message); });
    });
    f.click();
  }
  function imgBox(url, kind, cb, square) {
    var b = el('div', { class: 'item__img' + (url ? ' has' : '') + (square ? ' item__img--sq' : ''), title: 'Cambiar imagen', text: url ? '' : 'Subir imagen' });
    if (url) b.style.backgroundImage = 'url("' + url + '")';
    b.addEventListener('click', function () { upload(kind, cb); });
    return b;
  }
  function tools(arr, i) {
    return el('div', { class: 'item__tools' }, [
      el('button', { class: 'ib', type: 'button', title: 'Subir', 'aria-label': 'Subir', on: { click: function () { if (i > 0) { var t = arr[i - 1]; arr[i - 1] = arr[i]; arr[i] = t; changed(true); } } } }, [icon('up')]),
      el('button', { class: 'ib', type: 'button', title: 'Bajar', 'aria-label': 'Bajar', on: { click: function () { if (i < arr.length - 1) { var t = arr[i + 1]; arr[i + 1] = arr[i]; arr[i] = t; changed(true); } } } }, [icon('down')]),
      el('button', { class: 'ib', type: 'button', title: 'Quitar', 'aria-label': 'Quitar', on: { click: function () { arr.splice(i, 1); changed(true); } } }, [icon('x')])
    ]);
  }
  // Lista de imágenes con liga (banners, marcas).
  function imageList(arr, kind, opts) {
    opts = opts || {};
    var box = el('div', { class: 'items' });
    arr.forEach(function (it, i) {
      var fields = [
        text(it, 'link', null, { ph: 'Liga al tocar (ej. /d/escolar o /ofertas)' }),
        text(it, 'alt', null, { ph: 'Descripción (accesibilidad y SEO)' })
      ];
      if (opts.caption) {
        fields.push(text(it, 'title', null, { ph: 'Título sobre la imagen (opcional)' }));
        fields.push(text(it, 'cta', null, { ph: 'Texto del botón (opcional)' }));
      }
      box.appendChild(el('div', { class: 'item' }, [
        imgBox(it.url, kind, function (u) { it.url = u; changed(true); }, opts.square),
        el('div', { class: 'item__fields' }, fields.map(function (f) { f.classList.add('inp'); return f; })),
        tools(arr, i)
      ]));
    });
    if (!opts.max || arr.length < opts.max) {
      box.appendChild(el('button', { class: 'add', type: 'button', text: '+ ' + (opts.addLabel || 'Agregar imagen'), on: { click: function () { upload(kind, function (u) { arr.push({ url: u, link: '', alt: '' }); changed(true); }); } } }));
    }
    return box;
  }
  function box(title, kids, help, extra) {
    return el('div', { class: 'box' }, [el('h3', {}, [title, extra || null]), help ? el('p', { class: 'help', text: help, style: 'margin:-4px 0 10px' }) : null].concat(kids));
  }
  function head(title, lead) { return [el('h2', { text: title }), lead ? el('p', { class: 'lead', text: lead }) : null]; }

  // ---------- paneles ----------
  var PANELS = {};

  PANELS.plantilla = function () {
    var list = el('div', { class: 'themes' });
    S.st.themes.forEach(function (t) {
      var on = t.id === S.d.theme;
      var pre = el('img', { class: 'th__pre', src: t.preview, alt: 'Vista de ' + t.name, loading: 'lazy' });
      pre.addEventListener('error', function () {
        var tk = t.tokens;
        var mock = el('div', { class: 'th__mock' }, [
          el('div', { style: 'height:18%;background:' + tk.primary }),
          el('div', { style: 'flex:1;background:linear-gradient(120deg,' + tk.primary + ',' + tk.accent + ');opacity:.85' }),
          el('div', { style: 'height:22%;background:' + (tk.surface || '#f3f4f6') })
        ]);
        pre.replaceWith(mock);
      });
      list.appendChild(el('div', { class: 'th' + (on ? ' is-on' : '') }, [pre, el('div', { class: 'th__body' }, [
        el('h3', {}, [t.name, on ? el('span', { class: 'badge', text: 'En uso' }) : null]),
        el('p', { text: t.description }),
        el('div', { class: 'chips' }, (t.best_for || []).map(function (b) { return el('span', { class: 'chip', text: b }); })),
        on ? null : el('button', { class: 'ed-btn ed-btn--primary ed-btn--sm', type: 'button', text: 'Usar esta plantilla', on: { click: function () {
          S.d.theme = t.id;
          // El acomodo del inicio pasa a ser el de la plantilla; el CONTENIDO (banners,
          // textos, contacto) vive aparte y se conserva.
          S.d.home = [];
          S.d.brand.primary = ''; S.d.brand.accent = ''; S.d.brand.font = ''; S.d.brand.radius = '';
          changed(true); toast('Plantilla «' + t.name + '» aplicada al borrador');
        } } })
      ])]));
    });
    return head('Plantilla', 'Elige cómo se ve tu tienda. Tus banners, textos, contacto y pagos se conservan al cambiar de plantilla.').concat([list]);
  };

  PANELS.marca = function () {
    var b = S.d.brand, st = S.st.tenant, th = themeOf(S.d.theme);
    var palettes = [['#14409a', '#e3002b'], ['#0f7b4f', '#ff7a1a'], ['#1f1b18', '#b07a4f'], ['#2b2d42', '#e85d3f'], ['#6d28d9', '#f59e0b'], ['#0e7490', '#f43f5e'], ['#9a3412', '#16a34a'], ['#be185d', '#1e3a8a']];
    var sw = el('div', { class: 'sw-colors' }, palettes.map(function (p) {
      return el('button', { type: 'button', title: p.join(' + '), on: { click: function () { b.primary = p[0]; b.accent = p[1]; b.use_pos_colors = false; changed(true); } } }, [el('span', { style: 'background:' + p[0] }), el('span', { style: 'background:' + p[1] })]);
    }));
    function color(key, label, def) {
      var c = el('input', { type: 'color', value: b[key] || def });
      var t = el('input', { type: 'text', value: b[key] || '', placeholder: def + ' (de la plantilla)' });
      c.addEventListener('input', function () { b[key] = c.value; t.value = c.value; b.use_pos_colors = false; changed(); });
      t.addEventListener('change', function () { b[key] = t.value.trim(); changed(true); });
      return field(label, el('div', { class: 'color' }, [c, t]));
    }
    var logoBox = el('div', { class: 'item' }, [
      imgBox(b.logo_url || st.logo, 'logo', function (u) { b.logo_url = u; changed(true); }),
      el('div', { class: 'item__fields' }, [el('p', { class: 'help', text: b.logo_url ? 'Logo propio de la tienda.' : (st.logo ? 'Usando el logo que manda tu POS.' : 'Sube tu logo (PNG con fondo transparente se ve mejor).') }),
        b.logo_url ? el('button', { class: 'ed-btn ed-btn--ghost ed-btn--sm', type: 'button', text: 'Usar el logo del POS', on: { click: function () { b.logo_url = ''; changed(true); } } }) : null])
    ]);
    var fonts = [{ value: '', label: 'El de la plantilla (' + (th.tokens.font || '') + ')' }].concat(S.st.fonts.map(function (f) { return { value: f.key, label: f.label }; }));
    return head('Marca', 'Nombre, logo, colores y tipografía. Por omisión se usan los de tu POS y los de la plantilla.').concat([
      box('Nombre y logo', [text(b, 'name', 'Nombre de la tienda', { ph: st.pos_name || st.name }), logoBox]),
      box('Colores', [
        (st.brand_primary ? toggle(b, 'use_pos_colors', 'Usar los colores de mi POS', st.brand_primary + (st.brand_secondary ? ' · ' + st.brand_secondary : ''), true) : null),
        el('p', { class: 'help', text: 'Combinaciones sugeridas:' }), sw,
        color('primary', 'Color principal', th.tokens.primary), color('accent', 'Color de acento (ofertas, botones)', th.tokens.accent)
      ]),
      box('Tipografía y esquinas', [select(b, 'font', 'Tipografía', fonts, null, true),
        field('Esquinas', seg(b, 'radius', [{ value: '', label: 'Plantilla' }, { value: 'round', label: 'Redondas' }, { value: 'soft', label: 'Suaves' }, { value: 'square', label: 'Rectas' }]))])
    ]);
  };

  PANELS.inicio = function () {
    var list = home();
    var wrap = el('div', { class: 'secs' });
    list.forEach(function (s, i) {
      var tdef = sectionType(s.type) || { name: s.type, fields: [] };
      s.settings = s.settings || {};
      var key = s.id || (s.type + i);
      var en = el('input', { type: 'checkbox' }); en.checked = !!s.enabled;
      en.addEventListener('change', function () { s.enabled = en.checked; changed(true); });
      var body = null;
      if (S.open[key]) {
        var fields = tdef.fields.map(function (f) { return settingField(s.settings, f); });
        if (tdef.content) fields.unshift(el('p', { class: 'help', text: 'El contenido se edita en: ' + tdef.content }));
        body = el('div', { class: 'sec__body' }, fields.length ? fields : [el('p', { class: 'help', text: 'Esta sección no tiene ajustes.' })]);
      }
      wrap.appendChild(el('div', { class: 'sec' + (s.enabled ? '' : ' is-off') }, [
        el('div', { class: 'sec__row' }, [
          el('div', { class: 'sec__name', on: { click: function () { S.open[key] = !S.open[key]; render(); } } }, [el('strong', { text: (s.settings.title || tdef.name) }), el('small', { text: tdef.name })]),
          el('label', { class: 'sw', title: 'Mostrar' }, [en, el('i')]),
          tools(list, i)
        ]), body]));
    });
    var add = el('select', { class: 'inp' }, [el('option', { value: '', text: '+ Agregar sección…' })].concat(S.st.section_types.map(function (t) { return el('option', { value: t.type, text: t.name + ' — ' + t.description }); })));
    add.addEventListener('change', function () {
      if (!add.value) return;
      var t = sectionType(add.value), settings = {};
      t.fields.forEach(function (f) { if (f.default !== undefined) settings[f.key] = f.default; });
      var id = add.value + '-' + Date.now().toString(36);
      list.push({ id: id, type: add.value, enabled: true, settings: settings });
      S.open[id] = true; changed(true);
    });
    return head('Página de inicio', 'Ordena, oculta o agrega secciones. Las vitrinas se llenan solas con tu catálogo del POS.').concat([wrap, el('div', { style: 'margin-top:12px' }, [add]),
      el('button', { class: 'ed-btn ed-btn--ghost ed-btn--sm', type: 'button', style: 'margin-top:12px', text: 'Restablecer el acomodo de la plantilla', on: { click: function () { ask('Restablecer el inicio', 'Se vuelve al acomodo original de la plantilla. Tus banners, textos y demás contenido no se pierden.', 'Restablecer').then(function (ok) { if (ok) { S.d.home = []; changed(true); } }); } } })]);
  };

  function settingField(obj, f) {
    if (obj[f.key] === undefined && f.default !== undefined) obj[f.key] = f.default;
    switch (f.type) {
      case 'textarea': return text(obj, f.key, f.label, { area: true, help: f.help });
      case 'number': return text(obj, f.key, f.label, { type: 'number', num: true, help: f.help });
      case 'toggle': return toggle(obj, f.key, f.label, f.help);
      case 'select': return select(obj, f.key, f.label, f.options, f.help, true);
      case 'department': return select(obj, f.key, f.label, [{ value: '', label: '—' }].concat(S.st.departments.map(function (d) { return { value: d.uuid, label: d.name + ' (' + d.count + ')' }; })), f.help, true);
      case 'departments': {
        var sel = obj[f.key] = obj[f.key] || [];
        var boxEl = el('div', {});
        S.st.departments.forEach(function (d) {
          var c = el('input', { type: 'checkbox' }); c.checked = sel.indexOf(d.uuid) >= 0;
          c.addEventListener('change', function () { var i = sel.indexOf(d.uuid); if (c.checked && i < 0) sel.push(d.uuid); if (!c.checked && i >= 0) sel.splice(i, 1); changed(); });
          boxEl.appendChild(el('label', { class: 'tog' }, [el('span', { text: d.name + ' (' + d.count + ')' }), el('span', { class: 'sw' }, [c, el('i')])]));
        });
        return field(f.label, boxEl, f.help);
      }
      default: return text(obj, f.key, f.label, { help: f.help });
    }
  }

  PANELS.contenido = function () {
    var d = S.d;
    d.announcement = d.announcement || { enabled: false, messages: [] };
    d.banners = d.banners || {}; ['hero', 'side', 'promo'].forEach(function (k) { d.banners[k] = d.banners[k] || []; });
    d.brands = d.brands || []; d.trust = d.trust || [];
    var msgs = el('div', { class: 'items' });
    d.announcement.messages.forEach(function (m, i) {
      var inp = el('input', { class: 'inp', type: 'text', value: m });
      inp.addEventListener('input', function () { d.announcement.messages[i] = inp.value; changed(); });
      msgs.appendChild(el('div', { class: 'row' }, [inp, el('button', { class: 'ib', type: 'button', title: 'Quitar', 'aria-label': 'Quitar mensaje', on: { click: function () { d.announcement.messages.splice(i, 1); changed(true); } } }, [icon('x')])]));
    });
    if (d.announcement.messages.length < 6) msgs.appendChild(el('button', { class: 'add', type: 'button', text: '+ Agregar mensaje', on: { click: function () { d.announcement.messages.push(''); changed(true); } } }));
    var trust = el('div', { class: 'items' });
    d.trust.forEach(function (t, i) {
      trust.appendChild(el('div', { class: 'item' }, [el('div', { class: 'item__fields' }, [
        select(t, 'icon', null, S.st.icons.map(function (n) { return { value: n, label: 'Ícono: ' + n }; })),
        text(t, 'title', null, { ph: 'Título' }), text(t, 'text', null, { ph: 'Texto' })
      ].map(function (x) { x.classList.add('inp'); return x; })), tools(d.trust, i)]));
    });
    if (d.trust.length < 6) trust.appendChild(el('button', { class: 'add', type: 'button', text: '+ Agregar beneficio', on: { click: function () { d.trust.push({ icon: 'check', title: '', text: '' }); changed(true); } } }));
    return head('Contenido', 'Tus banners y textos. Son tuyos, no de la plantilla: se conservan si cambias de diseño.').concat([
      box('Barra de anuncios', [toggle(d.announcement, 'enabled', 'Mostrar barra de anuncios', null, true), msgs], 'Mensajes cortos que rotan arriba de la página (promociones, meses sin intereses, horarios).'),
      box('Banners principales', [imageList(d.banners.hero, 'banner', { caption: true, max: 8 })], 'Recomendado: 1600×600 px. Si no subes ninguno, se muestra un banner de texto con tus colores.'),
      box('Banners laterales', [imageList(d.banners.side, 'side', { max: 2, addLabel: 'Agregar banner lateral' })], 'Se muestran junto al banner principal cuando la sección usa el acomodo «Dividido».'),
      box('Banners promocionales', [imageList(d.banners.promo, 'promo', { max: 8 })], 'Franja de 2 a 4 banners (recomendado 1200×500 px).'),
      box('Marcas', [imageList(d.brands, 'brand', { max: 18, square: true, addLabel: 'Agregar logo de marca' })]),
      box('Beneficios', [trust]),
      box('Eslogan', [text(d, 'slogan', null, { ph: 'Ej. Los mejores precios de la colonia' })])
    ]);
  };

  PANELS.catalogo = function () {
    var c = S.d.catalog, st = S.st.stats;
    c.excluded_departments = c.excluded_departments || []; c.department_images = c.department_images || {}; c.stock_keys = c.stock_keys || [];
    var stats = el('div', { class: 'stats' }, [
      el('div', { class: 'stat' }, [el('strong', { text: String(st.Products) }), el('span', { text: 'productos con precio' })]),
      el('div', { class: 'stat' }, [el('strong', { text: String(st.WithImage) }), el('span', { text: 'con foto' })]),
      el('div', { class: 'stat' }, [el('strong', { text: String(st.InStock) }), el('span', { text: 'con existencia' })]),
      el('div', { class: 'stat' }, [el('strong', { text: String(S.st.departments.length) }), el('span', { text: 'departamentos' })])
    ]);
    var sync = S.st.tenant.last_snapshot_at ? 'Última sincronización con tu POS: ' + new Date(S.st.tenant.last_snapshot_at).toLocaleString('es-MX') : 'Tu POS aún no envía el catálogo.';
    var locs = el('div', {});
    if (!S.st.stock_locations.length) locs.appendChild(el('p', { class: 'help', text: 'Tu POS todavía no manda existencias (categoría «Existencias» del sistema conectado).' }));
    S.st.stock_locations.forEach(function (l) {
      var cb = el('input', { type: 'checkbox' }); cb.checked = c.stock_keys.indexOf(l.Key) >= 0;
      cb.addEventListener('change', function () { var i = c.stock_keys.indexOf(l.Key); if (cb.checked && i < 0) c.stock_keys.push(l.Key); if (!cb.checked && i >= 0) c.stock_keys.splice(i, 1); changed(); });
      locs.appendChild(el('label', { class: 'tog' }, [el('span', {}, [l.Label || l.Name, el('small', { text: (l.IsLocal ? 'Almacén de esta tienda' : 'Otra sucursal') + (l.Stale ? ' · dato viejo' : '') })]), el('span', { class: 'sw' }, [cb, el('i')])]));
    });
    var depts = el('div', { class: 'depts' });
    S.st.departments.forEach(function (d) {
      var vis = el('input', { type: 'checkbox' }); vis.checked = c.excluded_departments.indexOf(d.uuid) < 0;
      vis.addEventListener('change', function () { var i = c.excluded_departments.indexOf(d.uuid); if (!vis.checked && i < 0) c.excluded_departments.push(d.uuid); if (vis.checked && i >= 0) c.excluded_departments.splice(i, 1); changed(); });
      var img = el('div', { class: 'dept__ic' + (c.department_images[d.uuid] ? ' has' : ''), title: 'Imagen del departamento' });
      if (c.department_images[d.uuid]) img.style.backgroundImage = 'url("' + c.department_images[d.uuid] + '")';
      img.addEventListener('click', function () { upload('department', function (u) { c.department_images[d.uuid] = u; changed(true); }); });
      depts.appendChild(el('div', { class: 'dept' }, [img, el('div', { class: 'dept__name' }, [el('strong', { text: d.name }), el('small', { text: d.count + ' productos' + (d.disabled ? ' · deshabilitado en el POS' : '') })]), el('label', { class: 'sw', title: 'Mostrar en la tienda' }, [vis, el('i')])]));
    });
    var levels = [0, 1, 2, 3, 4].map(function (n) { return { value: n, label: 'Precio ' + (n + 1) + (n === 0 ? ' (público general)' : '') }; });
    return head('Catálogo', 'Lo que se publica sale de tu POS. Aquí decides qué se ve y con qué precio.').concat([stats,
      el('div', { class: 'note note--info', text: sync }),
      S.st.tenant.scale_suspect ? el('div', { class: 'note', text: 'Los precios recibidos parecen estar en otra escala (¿POS sin actualizar?). Soporte debe revisarlo antes de publicar.' }) : null,
      box('Precios', [select(c, 'price_level', 'Lista de precios para la tienda', levels, 'Si un producto no tiene precio en esa lista se usa la anterior, como en el POS.', true)]),
      box('Existencias', [
        select(c, 'inventory_mode', 'Modo', [{ value: 'track', label: 'Respetar existencias (no vender lo agotado)' }, { value: 'ignore', label: 'Vender sin revisar existencias' }], null, true),
        field('Almacenes que surten la tienda', locs, 'Elige sólo los que pueden entregar pedidos en línea. Sin selección se usan los almacenes de la matriz.'),
        toggle(c, 'hide_out_of_stock', 'Ocultar productos agotados'),
        toggle(c, 'hide_without_image', 'Ocultar productos sin foto', 'Tip: la app ProductShot de Nestor toma las fotos desde el iPad.')
      ]),
      box('Fichas', [toggle(c, 'show_sku', 'Mostrar el código del producto', null, true), c.show_sku ? text(c, 'sku_label', 'Etiqueta del código', { ph: 'Código' }) : null,
        text(c, 'products_per_page', 'Productos por página', { type: 'number', num: true })]),
      box('Departamentos', [depts], 'Apaga los que no quieras vender en línea. Toca el cuadro para subir una imagen; si no, se usa un ícono automático.')
    ]);
  };

  PANELS.entrega = function () {
    var co = S.d.checkout, p = co.payments;
    p.transfer = p.transfer || {}; p.mercadopago = p.mercadopago || {};
    S.d.pickup = S.d.pickup || [];
    var pts = el('div', { class: 'items' });
    S.d.pickup.forEach(function (pt, i) {
      var locOpts = [{ value: '', label: 'Almacén que lo surte…' }].concat(S.st.stock_locations.map(function (l) { return { value: l.Key, label: l.Label || l.Name }; }));
      pts.appendChild(el('div', { class: 'item' }, [el('div', { class: 'item__fields' }, [
        text(pt, 'name', null, { ph: 'Nombre (ej. Sucursal Centro)' }), text(pt, 'address', null, { ph: 'Dirección' }),
        text(pt, 'hours', null, { ph: 'Horario (ej. Lun a Sáb 9 a 20 h)' }), text(pt, 'map_url', null, { ph: 'Liga de Google Maps (opcional)' }),
        select(pt, 'key', null, locOpts), toggle(pt, 'enabled', 'Disponible')
      ].map(function (x) { if (x.tagName !== 'LABEL') x.classList.add('inp'); return x; })), tools(S.d.pickup, i)]));
    });
    pts.appendChild(el('button', { class: 'add', type: 'button', text: '+ Agregar punto de entrega', on: { click: function () { S.d.pickup.push({ key: '', name: '', address: '', hours: '', enabled: true }); changed(true); } } }));
    var mpTok = el('input', { type: 'password', placeholder: p.mercadopago.has_access_token ? '•••• guardado (escribe para reemplazar)' : 'APP_USR-…' });
    var mpSave = el('button', { class: 'ed-btn ed-btn--ghost ed-btn--sm', type: 'button', text: 'Guardar token', on: { click: function () {
      api('/mercadopago', { method: 'PUT', json: { access_token: mpTok.value } }).then(function (j) { p.mercadopago.has_access_token = j.has_access_token; mpTok.value = ''; toast('Token guardado cifrado'); render(); }).catch(function (e) { toast(e.message); });
    } } });
    return head('Entrega y pago', 'Cómo reciben y pagan tus clientes. Los métodos sin integración funcionan desde el primer día.').concat([
      box('Recoger en tienda', [toggle(co, 'pickup', 'Permitir recoger en tienda', null, true), co.pickup ? pts : null]),
      box('Envío a domicilio', [toggle(co, 'delivery', 'Hacer envíos a domicilio', null, true),
        co.delivery ? el('div', { class: 'grid2' }, [money(co, 'delivery_fee_cents', 'Costo de envío ($)'), money(co, 'free_delivery_over_cents', 'Gratis desde ($)', '0 = nunca gratis')]) : null,
        co.delivery ? zipsField(co) : null, co.delivery ? text(co, 'delivery_note', 'Nota de entrega', { ph: 'Ej. Entregamos el mismo día antes de las 6 pm' }) : null]),
      box('Pedido mínimo', [money(co, 'min_order_cents', 'Monto mínimo ($)', '0 = sin mínimo')]),
      box('Formas de pago', [
        co.pickup ? toggle(p, 'cash_on_pickup', 'Pago al recoger', 'Efectivo o tarjeta en mostrador') : null,
        co.delivery ? toggle(p, 'cash_on_delivery', 'Efectivo contra entrega') : null,
        co.delivery ? toggle(p, 'card_on_delivery', 'Tarjeta contra entrega', 'Llevas terminal al entregar') : null,
        toggle(p, 'whatsapp', 'Enviar pedido por WhatsApp', 'Confirmas y cobras por chat. Requiere tu WhatsApp en Contacto.'),
        toggle(p.transfer, 'enabled', 'Transferencia / depósito', null, true),
        p.transfer.enabled ? el('div', { class: 'grid2' }, [text(p.transfer, 'bank', 'Banco'), text(p.transfer, 'holder', 'Titular')]) : null,
        p.transfer.enabled ? text(p.transfer, 'clabe', 'CLABE (18 dígitos)') : null,
        toggle(p.mercadopago, 'enabled', 'Pago en línea con Mercado Pago', 'Tarjeta, OXXO y saldo. Necesitas tu access token de Mercado Pago.', true),
        p.mercadopago.enabled ? el('div', {}, [toggle(p.mercadopago, 'sandbox', 'Modo de pruebas (sandbox)'), text(p.mercadopago, 'public_key', 'Public key'),
          field('Access token', el('div', { class: 'row' }, [mpTok, mpSave]), 'Se guarda cifrado y nunca vuelve a mostrarse.')]) : null
      ]),
      box('Factura y confirmación', [toggle(co, 'allow_invoice_request', 'Permitir pedir factura (RFC)', 'El pedido llega al POS marcado y el cliente factura con su ticket en el portal de Nestor.'),
        text(co, 'confirmation_note', 'Mensaje al confirmar', { area: true, rows: 2, ph: 'Ej. Te avisamos por WhatsApp cuando tu pedido esté listo.' })])
    ]);
  };
  function zipsField(co) {
    var t = el('textarea', { class: 'inp', rows: 2, placeholder: 'Ej. 64000, 64010, 64020 (vacío = cualquiera)' });
    t.value = (co.delivery_zips || []).join(', ');
    t.addEventListener('input', function () { co.delivery_zips = t.value.split(/[\s,;]+/).filter(Boolean); changed(); });
    return field('Códigos postales con entrega', t);
  }

  PANELS.contacto = function () {
    var c = S.d.contact, n = S.d.nav, so = S.d.social = S.d.social || {};
    n.links = n.links || [];
    var links = el('div', { class: 'items' });
    n.links.forEach(function (l, i) {
      links.appendChild(el('div', { class: 'item' }, [el('div', { class: 'item__fields' }, [text(l, 'label', null, { ph: 'Texto (ej. Mayoreo)' }), text(l, 'url', null, { ph: 'Liga (ej. /pagina/mayoreo)' })].map(function (x) { x.classList.add('inp'); return x; })), tools(n.links, i)]));
    });
    if (n.links.length < 6) links.appendChild(el('button', { class: 'add', type: 'button', text: '+ Agregar liga al encabezado', on: { click: function () { n.links.push({ label: '', url: '' }); changed(true); } } }));
    return head('Contacto y navegación', 'Datos que se muestran en el encabezado, el pie y los botones de WhatsApp.').concat([
      box('Contacto', [text(c, 'whatsapp', 'WhatsApp para pedidos', { ph: '10 dígitos' }), toggle(c, 'floating_whatsapp', 'Botón flotante de WhatsApp'),
        text(c, 'phone', 'Teléfono'), text(c, 'email', 'Correo'), text(c, 'address', 'Dirección'), text(c, 'hours', 'Horario'), text(c, 'map_url', 'Liga de Google Maps')]),
      box('Redes sociales', [text(so, 'facebook', 'Facebook'), text(so, 'instagram', 'Instagram'), text(so, 'tiktok', 'TikTok'), text(so, 'youtube', 'YouTube')]),
      box('Encabezado', [toggle(n, 'show_offers', 'Liga «Ofertas»'), toggle(n, 'show_locations', 'Liga «Sucursales»'),
        toggle(n, 'show_invoice', 'Liga «Facturación»', 'Lleva al portal de autofacturación de Nestor: tus clientes facturan con su ticket.'), links]),
      box('Pie de página', [text(S.d.footer, 'legal', 'Texto legal (opcional)', { ph: 'Ej. Precios sujetos a cambio sin previo aviso.' }), toggle(S.d.footer, 'show_payments', 'Mostrar formas de pago')])
    ]);
  };

  PANELS.paginas = function () {
    S.d.pages = S.d.pages || [];
    var list = el('div', { class: 'items' });
    S.d.pages.forEach(function (p, i) {
      list.appendChild(el('div', { class: 'item' }, [el('div', { class: 'item__fields' }, [
        text(p, 'title', null, { ph: 'Título' }), text(p, 'body', null, { area: true, rows: 6 }), toggle(p, 'in_footer', 'Mostrar en el pie'),
        el('p', { class: 'help', text: '/pagina/' + (p.slug || '…') + ' · admite **negritas**, listas con «- » y ligas [texto](https://…)' })
      ].map(function (x) { if (x.tagName === 'INPUT' || x.tagName === 'TEXTAREA') x.classList.add('inp'); return x; })), tools(S.d.pages, i)]));
    });
    list.appendChild(el('button', { class: 'add', type: 'button', text: '+ Nueva página', on: { click: function () { S.d.pages.push({ title: 'Nueva página', body: '', in_footer: true }); changed(true); } } }));
    return head('Páginas', 'Políticas y páginas informativas. Ya incluyen textos base con el nombre de tu negocio: revísalos.').concat([list]);
  };

  PANELS.seo = function () {
    var s = S.d.seo = S.d.seo || {};
    var share = el('div', { class: 'item' }, [imgBox(s.share_image, 'share', function (u) { s.share_image = u; changed(true); }),
      el('div', { class: 'item__fields' }, [el('p', { class: 'help', text: 'Imagen al compartir la tienda en WhatsApp o redes (1200×630 px).' })])]);
    return head('Google y redes', 'Cómo aparece tu tienda al buscarla o compartirla. Cada producto ya genera sus propios datos para Google (precio, existencia, código de barras).').concat([
      box('Buscadores', [text(s, 'title', 'Título', { ph: S.st.tenant.name }), text(s, 'description', 'Descripción', { area: true, rows: 3, ph: 'Compra en línea en …' })]),
      box('Al compartir', [share])
    ]);
  };

  var TABS = [
    ['plantilla', 'Plantilla', 'M3 3h18v18H3zM3 9h18M9 21V9'],
    ['marca', 'Marca', 'M12 3a9 9 0 1 0 0 18c1.1 0 1.6-.8 1.6-1.6 0-.5-.2-.8-.4-1.1-.3-.3-.4-.6-.4-1.1 0-.9.7-1.6 1.6-1.6H16a5 5 0 0 0 5-5C21 6.4 17 3 12 3z'],
    ['inicio', 'Inicio', 'M3 11 12 3l9 8M5 9.5V21h14V9.5'],
    ['contenido', 'Contenido', 'M4 5h16v14H4zM4 15l4-4 4 4 3-3 5 5'],
    ['catalogo', 'Catálogo', 'M21 8 12 3 3 8v8l9 5 9-5zM3 8l9 5 9-5M12 13v8'],
    ['entrega', 'Entrega y pago', 'M3 6.5h11v9.5H3zM14 9.5h4l3 3.5v3h-7'],
    ['contacto', 'Contacto', 'M22 16.9v3a2 2 0 0 1-2.2 2 19.8 19.8 0 0 1-8.6-3.1 19.5 19.5 0 0 1-6-6A19.8 19.8 0 0 1 2.1 4.2 2 2 0 0 1 4.1 2h3a2 2 0 0 1 2 1.7'],
    ['paginas', 'Páginas', 'M14 3H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9zM14 3v6h6'],
    ['seo', 'Google', 'M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14zM20 20l-3.5-3.5']
  ];

  function renderTabs() {
    var nav = document.getElementById('ed-tabs');
    nav.innerHTML = '';
    TABS.forEach(function (t) {
      var b = el('button', { class: 'ed-tab' + (S.tab === t[0] ? ' is-on' : ''), type: 'button', on: { click: function () { S.tab = t[0]; render(); panel.scrollTop = 0; } } });
      b.innerHTML = '<svg viewBox="0 0 24 24"><path d="' + t[2] + '"/></svg>';
      b.appendChild(document.createTextNode(t[1]));
      nav.appendChild(b);
    });
  }
  function render() {
    renderTabs();
    var top = panel.scrollTop;
    panel.innerHTML = '';
    PANELS[S.tab]().forEach(function (n) { if (n) panel.appendChild(n); });
    panel.scrollTop = top;
  }

  // ---------- arranque ----------
  document.querySelectorAll('[data-device]').forEach(function (b) {
    b.addEventListener('click', function () {
      document.querySelectorAll('[data-device]').forEach(function (x) { x.classList.toggle('is-on', x === b); });
      document.getElementById('ed-frame-wrap').classList.toggle('is-mobile', b.getAttribute('data-device') === 'mobile');
    });
  });
  document.getElementById('ed-publish').addEventListener('click', function () {
    var btn = this; btn.disabled = true;
    clearTimeout(S.timer);
    var go = function () {
      api('/publish', { method: 'POST' }).then(function (j) { status('Publicado · versión ' + j.version, 'is-ok'); toast('¡Tu tienda está actualizada!'); })
        .catch(function (e) { btn.disabled = false; toast('No se pudo publicar: ' + e.message); });
    };
    if (S.saving) setTimeout(go, 600); else api('/draft', { method: 'PUT', json: S.d }).then(go);
  });
  document.getElementById('ed-discard').addEventListener('click', function () {
    ask('Descartar cambios', 'El borrador vuelve a la versión publicada. Lo que no hayas publicado se pierde.', 'Descartar').then(function (ok) {
      if (ok) api('/discard', { method: 'POST' }).then(load);
    });
  });

  function load() {
    return api('/state').then(function (st) {
      S.st = st; S.d = st.draft;
      ['brand', 'contact', 'nav', 'footer', 'catalog', 'checkout'].forEach(function (k) { S.d[k] = S.d[k] || {}; });
      S.d.checkout.payments = S.d.checkout.payments || {};
      document.getElementById('ed-store').textContent = st.tenant.name;
      var a = document.getElementById('ed-url'); a.textContent = st.tenant.url.replace(/^https?:\/\//, '') + ' ↗'; a.href = st.tenant.url;
      status(st.has_unpublished ? 'Hay cambios sin publicar' : 'Todo publicado · versión ' + st.published_version, st.has_unpublished ? 'is-dirty' : 'is-ok');
      document.getElementById('ed-publish').disabled = !st.has_unpublished;
      if (!frame.src) frame.src = '/?_preview=1';
      render();
    }).catch(function (e) { panel.innerHTML = ''; panel.appendChild(el('div', { class: 'note', text: e.message })); });
  }
  load();
})();
