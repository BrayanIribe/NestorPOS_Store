// Gestor › Apariencia › Carrusel.
//
//  1. Editor de imagen (modal): al elegir una imagen se acomoda sobre el cuadro
//     EXACTO del carrusel (arrastrar, zoom, llenar/completa, relleno). Al aplicar,
//     el navegador genera la imagen final ya recortada (2400 px; 1200 la de
//     celular) y ésa es la que se sube: la tienda la muestra idéntica en cualquier
//     pantalla. La original y su posición también viajan, para volver a ajustar.
//  2. Vista previa en vivo (computadora y celular).
//  3. Arrastrar y soltar para ordenar.
(function () {
  'use strict';
  var form = document.querySelector('[data-slide-form]');
  if (form) setupForm(form);
  var list = document.querySelector('[data-sortable]');
  if (list) setupSort(list);

  function setupForm(form) {
    var $ = function (s) { return form.querySelector(s); };
    var urls = { d: null, m: null, v: null };
    ['d', 'm'].forEach(function (k) {
      var img = $('[data-pv="' + k + '"] img');
      if (img) urls[k] = img.getAttribute('src');
    });
    var inImg = $('input[name="imagen"]'), inMob = $('input[name="imagen_movil"]');
    var inOrig = $('[data-orig-input]'), inCrop = $('[data-crop-input]'), inKeep = $('[data-crop-keep]');
    // Fuente para volver a ajustar: lo que ya tenía la diapositiva o lo recién elegido.
    var src = { d: form.dataset.origSrc || '', m: form.dataset.mobSrc || '' };
    var crop = { d: form.dataset.crop || '', m: '' };
    var fresh = { d: null, m: null }; // File original elegido en esta sesión

    function val(name) {
      var el = form.querySelector('[name="' + name + '"]:checked') || form.querySelector('[name="' + name + '"]');
      return el ? el.value : '';
    }

    // ── Vista previa ───────────────────────────────────────────────────────
    function frame(k) {
      var box = $('[data-pv="' + k + '"]');
      var kind = val('tipo');
      var pv = document.createElement('span');
      pv.className = 'pv';
      if (kind === 'video') {
        if (val('ajuste') === 'contain') { pv.classList.add('fit-contain'); pv.style.background = val('relleno'); }
        if (val('enfoque')) pv.classList.add('focus-' + val('enfoque'));
      }
      if (kind === 'text') {
        pv.appendChild(textBanner());
      } else if (kind === 'video' && urls.v) {
        var v = document.createElement('video'); v.src = urls.v; v.muted = true; v.autoplay = true; v.loop = true; v.playsInline = true;
        pv.appendChild(v);
      } else {
        var u = (k === 'm' && urls.m) ? urls.m : urls.d;
        if (u) { var i = document.createElement('img'); i.src = u; i.alt = ''; pv.appendChild(i); }
        else { var ph = document.createElement('span'); ph.className = 'pv__ph'; ph.textContent = 'Elige una imagen'; pv.appendChild(ph); }
      }
      var title = $('[data-pv-title]').value, cta = $('[data-pv-cta]').value;
      if (kind !== 'text' && (title || cta)) {
        var cap = document.createElement('span'); cap.className = 'pv__cap'; cap.textContent = title;
        if (cta) { var em = document.createElement('em'); em.textContent = cta; cap.appendChild(em); }
        pv.appendChild(cap);
      }
      box.replaceChildren(pv);
    }
    // ── Banner de texto: el mismo diseño que pinta la tienda (theme.SlideCSS) ──
    var stImgURL = null;
    function sv(n) { var el = form.querySelector('[name="' + n + '"]'); return el ? el.value : ''; }
    function textBanner() {
      var bg = sv('st_bg');
      var t = document.createElement('span');
      t.className = 'pv__text st-size-' + (sv('st_tamano') || 'm') + ' st-al-' + (sv('st_alinear') || 'left') + ' st-va-' + (sv('st_vertical') || 'middle');
      if (bg === 'color') t.style.background = sv('st_color1');
      if (bg === 'gradient') t.style.background = 'linear-gradient(' + sv('st_angulo') + 'deg,' + sv('st_color1') + ',' + sv('st_color2') + ')';
      if (bg === 'image') {
        var img = stImgURL || ((form.querySelector('[data-st-img-url]') || {}).value || '');
        var o = (parseInt(sv('st_oscurecer'), 10) || 0) / 100;
        if (img) t.style.background = 'linear-gradient(rgba(0,0,0,' + o + '),rgba(0,0,0,' + o + ')),url("' + img + '") center/cover no-repeat';
      }
      t.style.color = sv('st_texto');
      var opt = form.querySelector('[name="st_fuente"] option:checked');
      if (opt && opt.dataset.family) {
        t.style.setProperty('--st-font', opt.dataset.family);
        if (opt.dataset.href && !document.querySelector('link[href="' + opt.dataset.href + '"]')) {
          var l = document.createElement('link'); l.rel = 'stylesheet'; l.href = opt.dataset.href; document.head.appendChild(l);
        }
      }
      t.style.setProperty('--st-btn-bg', sv('st_btn_bg')); t.style.setProperty('--st-btn-fg', sv('st_btn_fg'));
      var tx = document.createElement('span'); tx.className = 'pv__tx';
      if (sv('st_superior')) { var sm = document.createElement('small'); sm.textContent = sv('st_superior'); tx.appendChild(sm); }
      var b = document.createElement('b'); b.textContent = $('[data-pv-title]').value || 'Título'; tx.appendChild(b);
      if (sv('subtitulo')) { var p = document.createElement('i'); p.textContent = sv('subtitulo'); tx.appendChild(p); }
      if ($('[data-pv-cta]').value) { var em = document.createElement('em'); em.textContent = $('[data-pv-cta]').value; tx.appendChild(em); }
      t.appendChild(tx);
      var ic = sv('st_icono') || 'bag', tpl = form.querySelector('template[data-icons]');
      var src = ic !== 'none' && tpl && tpl.content.querySelector('[data-icon="' + ic + '"]');
      if (src) { var art = document.createElement('span'); art.className = 'pv__art'; art.innerHTML = src.innerHTML; t.appendChild(art); }
      return t;
    }
    var stImgIn = form.querySelector('[data-st-img]');
    if (stImgIn) stImgIn.addEventListener('change', function () { if (stImgIn.files[0]) stImgURL = URL.createObjectURL(stImgIn.files[0]); render(); });

    function render() {
      var kind = val('tipo');
      var bgSel = sv('st_bg');
      form.querySelectorAll('[data-st-only]').forEach(function (el) {
        el.hidden = el.getAttribute('data-st-only').split(' ').indexOf(bgSel) < 0;
      });
      form.querySelectorAll('[data-only]').forEach(function (el) {
        el.hidden = el.getAttribute('data-only').split(' ').indexOf(kind) < 0;
      });
      form.querySelectorAll('[data-open-editor]').forEach(function (b) {
        var k = b.getAttribute('data-open-editor');
        b.hidden = !(fresh[k] || src[k]);
      });
      frame('d'); frame('m');
    }

    function setFiles(input, file) {
      var dt = new DataTransfer();
      if (file) dt.items.add(file);
      input.files = dt.files;
    }

    // ── Editor ─────────────────────────────────────────────────────────────
    var ed = $('[data-editor]'), edFrame = $('[data-ed-frame]'), edImg = $('[data-ed-img]');
    var edZoom = $('[data-ed-zoom]'), edBg = $('[data-ed-bg]');
    var st = null; // {k, W, H, nw, nh, s, tx, ty, sMin, sMax, file, url, keep}

    function clamp() {
      var dw = st.nw * st.s, dh = st.nh * st.s;
      st.tx = dw >= st.W ? Math.min(0, Math.max(st.W - dw, st.tx)) : Math.min(st.W - dw, Math.max(0, st.tx));
      st.ty = dh >= st.H ? Math.min(0, Math.max(st.H - dh, st.ty)) : Math.min(st.H - dh, Math.max(0, st.ty));
    }
    function paint() {
      clamp();
      edImg.style.left = st.tx + 'px'; edImg.style.top = st.ty + 'px';
      edImg.style.width = (st.nw * st.s) + 'px'; edImg.style.height = (st.nh * st.s) + 'px';
      edFrame.style.background = edBg.value;
      edZoom.value = Math.round(1000 * Math.log(st.s / st.sMin) / Math.log(st.sMax / st.sMin));
    }
    function setScale(s, ax, ay) { // conserva el punto (ax, ay) del cuadro bajo el cursor
      s = Math.min(st.sMax, Math.max(st.sMin, s));
      if (ax === undefined) { ax = st.W / 2; ay = st.H / 2; }
      st.tx = ax - (ax - st.tx) * (s / st.s);
      st.ty = ay - (ay - st.ty) * (s / st.s);
      st.s = s;
      paint();
    }
    function fit(mode) {
      var cover = Math.max(st.W / st.nw, st.H / st.nh), contain = Math.min(st.W / st.nw, st.H / st.nh);
      st.s = mode === 'contain' ? contain : cover;
      st.tx = (st.W - st.nw * st.s) / 2; st.ty = (st.H - st.nh * st.s) / 2;
      paint();
    }
    // El texto de la diapositiva encima de la imagen, como lo pinta la tienda
    // (.slide__cap): sólo si hay título, subtítulo o botón.
    function caption() {
      var cap = $('[data-ed-cap]'), hint = $('[data-ed-caphint]');
      var title = $('[name="titulo"]').value.trim(), sub = $('[name="subtitulo"]').value.trim(), cta = $('[name="boton"]').value.trim();
      var on = !!(title || sub || cta);
      cap.hidden = !on; hint.hidden = !on;
      cap.replaceChildren();
      if (!on) return;
      if (title) { var t = document.createElement('strong'); t.textContent = title; cap.appendChild(t); }
      if (sub) { var s = document.createElement('span'); s.textContent = sub; cap.appendChild(s); }
      if (cta) {
        var em = document.createElement('em'); em.textContent = cta;
        if (/^#[0-9a-f]{3,6}$/i.test(form.dataset.accent || '')) { em.style.background = form.dataset.accent; em.style.color = ink(form.dataset.accent); }
        cap.appendChild(em);
      }
    }
    // Texto legible sobre el color (como inkFor de la tienda).
    function ink(hex) {
      var h = hex.replace('#', ''); if (h.length === 3) h = h.replace(/./g, '$&$&');
      var r = parseInt(h.slice(0, 2), 16), g = parseInt(h.slice(2, 4), 16), b = parseInt(h.slice(4, 6), 16);
      return (0.299 * r + 0.587 * g + 0.114 * b) > 160 ? '#111827' : '#ffffff';
    }
    function open(k, url, file, cropStr, keep) {
      st = { k: k, file: file, url: url, keep: keep };
      caption();
      ed.hidden = false;
      document.body.classList.add('modal-open');
      edImg.onload = function () {
        var r = edFrame.getBoundingClientRect();
        st.W = r.width; st.H = r.height; st.nw = edImg.naturalWidth; st.nh = edImg.naturalHeight;
        var cover = Math.max(st.W / st.nw, st.H / st.nh), contain = Math.min(st.W / st.nw, st.H / st.nh);
        st.sMin = contain * 0.5; st.sMax = cover * 4;
        var c = (cropStr || '').split(',');
        if (c.length === 4) {
          st.s = (parseFloat(c[2]) * st.W) / st.nw; st.tx = parseFloat(c[0]) * st.W; st.ty = parseFloat(c[1]) * st.H;
          edBg.value = c[3];
          paint();
        } else { edBg.value = '#ffffff'; fit('cover'); }
      };
      edImg.src = url;
      $('[data-ed-apply]').focus();
    }
    function close() {
      ed.hidden = true;
      document.body.classList.remove('modal-open');
      st = null;
    }
    function apply() {
      var outW = st.k === 'm' ? 1200 : 2400, outH = Math.round(outW * st.H / st.W), k = outW / st.W;
      var cv = document.createElement('canvas'); cv.width = outW; cv.height = outH;
      var ctx = cv.getContext('2d');
      ctx.fillStyle = edBg.value; ctx.fillRect(0, 0, outW, outH);
      ctx.imageSmoothingQuality = 'high';
      ctx.drawImage(edImg, st.tx * k, st.ty * k, st.nw * st.s * k, st.nh * st.s * k);
      var s = st;
      var cropStr = [(s.tx / s.W).toFixed(5), (s.ty / s.H).toFixed(5), ((s.nw * s.s) / s.W).toFixed(5), edBg.value].join(',');
      cv.toBlob(function (blob) {
        var out = new File([blob], s.k === 'm' ? 'banner-celular.jpg' : 'banner.jpg', { type: 'image/jpeg' });
        if (s.k === 'm') {
          setFiles(inMob, out); urls.m = URL.createObjectURL(out);
        } else {
          setFiles(inImg, out); urls.d = URL.createObjectURL(out);
          inCrop.value = cropStr; crop.d = cropStr;
          if (s.file) { setFiles(inOrig, s.file); inKeep.value = ''; }
          else { setFiles(inOrig, null); inKeep.value = s.keep ? '1' : ''; }
        }
        close(); render();
      }, 'image/jpeg', 0.9);
    }

    // Elegir archivo = abrir el editor con esa imagen.
    function onPick(k, input) {
      var f = input.files[0];
      if (!f) return;
      if (!/^image\//.test(f.type)) return;
      fresh[k] = f;
      var u = URL.createObjectURL(f);
      setFiles(input, null); // nada se sube hasta que se aplique
      open(k, u, f, '', false);
    }
    inImg.addEventListener('change', function () { onPick('d', inImg); });
    inMob.addEventListener('change', function () { onPick('m', inMob); });
    form.querySelectorAll('[data-open-editor]').forEach(function (b) {
      b.addEventListener('click', function () {
        var k = b.getAttribute('data-open-editor');
        if (fresh[k]) { open(k, URL.createObjectURL(fresh[k]), fresh[k], crop[k], false); return; }
        // Original guardada: si la diapositiva ya tenía posición, se reajusta la misma
        // original; si no (subida antes del editor), la actual se manda como original.
        if (k === 'd' && !crop.d) {
          fetch(src.d).then(function (r) { return r.blob(); }).then(function (b2) {
            var f = new File([b2], 'original.jpg', { type: b2.type || 'image/jpeg' });
            fresh.d = f;
            open('d', URL.createObjectURL(f), f, '', false);
          });
          return;
        }
        open(k, src[k], null, crop[k], true);
      });
    });

    var drag = null;
    edFrame.addEventListener('pointerdown', function (e) {
      if (!st) return;
      e.preventDefault();
      edFrame.setPointerCapture(e.pointerId);
      drag = { x: e.clientX, y: e.clientY, tx: st.tx, ty: st.ty };
    });
    edFrame.addEventListener('pointermove', function (e) {
      if (!drag) return;
      st.tx = drag.tx + (e.clientX - drag.x); st.ty = drag.ty + (e.clientY - drag.y);
      paint();
    });
    ['pointerup', 'pointercancel'].forEach(function (t) { edFrame.addEventListener(t, function () { drag = null; }); });
    edFrame.addEventListener('wheel', function (e) {
      if (!st) return;
      e.preventDefault();
      var r = edFrame.getBoundingClientRect();
      setScale(st.s * Math.exp(-e.deltaY * 0.0015), e.clientX - r.left, e.clientY - r.top);
    }, { passive: false });
    edZoom.addEventListener('input', function () {
      setScale(st.sMin * Math.pow(st.sMax / st.sMin, edZoom.value / 1000));
    });
    form.querySelectorAll('[data-ed-fit]').forEach(function (b) {
      b.addEventListener('click', function () { fit(b.getAttribute('data-ed-fit')); });
    });
    $('[data-ed-center]').addEventListener('click', function () {
      st.tx = (st.W - st.nw * st.s) / 2; st.ty = (st.H - st.nh * st.s) / 2; paint();
    });
    edBg.addEventListener('input', function () { if (st) paint(); });
    $('[data-ed-cancel]').addEventListener('click', close);
    $('[data-ed-apply]').addEventListener('click', apply);
    document.addEventListener('keydown', function (e) { if (st && e.key === 'Escape') close(); });

    // ── Vista previa en vivo ───────────────────────────────────────────────
    form.addEventListener('change', function (e) {
      var t = e.target;
      if (t.matches('[data-pv-video]') && t.files[0]) urls.v = URL.createObjectURL(t.files[0]);
      render();
    });
    form.addEventListener('input', function (e) { if (e.target.matches('[data-pv-title],[data-pv-cta],[data-st],[name="subtitulo"]')) render(); });
    render();
  }

  // ── Arrastrar y soltar para ordenar (eventos de puntero: mouse y dedo) ─────
  function setupSort(list) {
    var drag = null;
    var order = function () {
      return Array.prototype.map.call(list.querySelectorAll('[data-i]'), function (r) { return r.dataset.i; }).join(',');
    };
    list.addEventListener('pointerdown', function (e) {
      var grip = e.target.closest('.grip');
      if (!grip) return;
      e.preventDefault();
      grip.setPointerCapture(e.pointerId);
      drag = { row: grip.closest('[data-i]'), y: e.clientY, before: order() };
      drag.row.classList.add('is-dragging');
    });
    list.addEventListener('pointermove', function (e) {
      if (!drag) return;
      drag.row.style.transform = 'translateY(' + (e.clientY - drag.y) + 'px)';
      var rows = Array.prototype.slice.call(list.querySelectorAll('[data-i]'));
      var m = drag.row.getBoundingClientRect(), center = m.top + m.height / 2;
      var me = rows.indexOf(drag.row);
      rows.forEach(function (r, idx) {
        if (r === drag.row) return;
        var b = r.getBoundingClientRect(), c = b.top + b.height / 2;
        if ((idx < me && center < c) || (idx > me && center > c)) {
          list.insertBefore(drag.row, idx < me ? r : r.nextSibling);
          drag.y = e.clientY; drag.row.style.transform = '';
        }
      });
    });
    function end() {
      if (!drag) return;
      var d = drag; drag = null;
      d.row.classList.remove('is-dragging'); d.row.style.transform = '';
      var now = order();
      if (now === d.before) return;
      list.classList.add('is-saving');
      fetch('/admin/apariencia/carrusel', { method: 'POST', credentials: 'same-origin',
        body: new URLSearchParams({ _csrf: list.dataset.csrf, accion: 'orden', orden: now }) })
        .then(function (r) { location.href = (r.redirected && r.url.indexOf('aviso=guardado') > 0) ? r.url : '/admin/apariencia/carrusel'; })
        .catch(function () { location.reload(); });
    }
    list.addEventListener('pointerup', end);
    list.addEventListener('pointercancel', end);
  }
})();
