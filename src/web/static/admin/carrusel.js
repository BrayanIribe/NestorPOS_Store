// Vista previa en vivo de una diapositiva del carrusel: muestra el archivo elegido
// (antes de subirlo) en el cuadro real, con el ajuste, el enfoque y el relleno.
(function () {
  var form = document.querySelector('[data-slide-form]');
  if (!form) return;
  var $ = function (s) { return form.querySelector(s); };
  var urls = { d: null, m: null, v: null };
  // Lo que ya tenía la diapositiva (al editar): se conserva si no se elige otro.
  ['d', 'm'].forEach(function (k) {
    var img = $('[data-pv="' + k + '"] img');
    if (img) urls[k] = img.getAttribute('src');
  });
  function val(name) {
    var el = form.querySelector('[name="' + name + '"]:checked') || form.querySelector('[name="' + name + '"]');
    return el ? el.value : '';
  }
  function frame(k) {
    var box = $('[data-pv="' + k + '"]');
    var kind = val('tipo');
    var pv = document.createElement('span');
    pv.className = 'pv';
    if (kind !== 'text') {
      if (val('ajuste') === 'contain') { pv.classList.add('fit-contain'); pv.style.background = val('relleno'); }
      if (val('enfoque')) pv.classList.add('focus-' + val('enfoque'));
    }
    if (kind === 'text') {
      var t = document.createElement('span'); t.className = 'pv__text'; t.textContent = $('[data-pv-title]').value || 'Título';
      pv.appendChild(t);
    } else if (kind === 'video' && urls.v) {
      var v = document.createElement('video'); v.src = urls.v; v.muted = true; v.autoplay = true; v.loop = true; v.playsInline = true;
      pv.appendChild(v);
    } else {
      var src = (k === 'm' && urls.m) ? urls.m : urls.d;
      if (src) { var i = document.createElement('img'); i.src = src; i.alt = ''; pv.appendChild(i); }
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
  function render() {
    var kind = val('tipo');
    form.querySelectorAll('[data-only]').forEach(function (el) {
      el.hidden = el.getAttribute('data-only').split(' ').indexOf(kind) < 0;
    });
    frame('d'); frame('m');
  }
  form.addEventListener('change', function (e) {
    var t = e.target;
    if (t.matches('[data-pv-src]') && t.files[0]) urls[t.getAttribute('data-pv-src')] = URL.createObjectURL(t.files[0]);
    if (t.matches('[data-pv-video]') && t.files[0]) urls.v = URL.createObjectURL(t.files[0]);
    render();
  });
  form.addEventListener('input', function (e) { if (e.target.matches('[data-pv-title],[data-pv-cta]')) render(); });
  render();
})();

// Arrastrar y soltar para ordenar el carrusel. Con eventos de puntero (sirve igual
// con mouse y con el dedo; el drag-and-drop nativo de HTML5 no funciona en iPhone).
// Al soltar se manda el orden nuevo (índices actuales) y se recarga.
(function () {
  var list = document.querySelector('[data-sortable]');
  if (!list) return;
  var drag = null;
  list.addEventListener('pointerdown', function (e) {
    var grip = e.target.closest('.grip');
    if (!grip) return;
    var row = grip.closest('[data-i]');
    e.preventDefault();
    grip.setPointerCapture(e.pointerId);
    var before = Array.prototype.map.call(list.querySelectorAll('[data-i]'), function (r) { return r.dataset.i; }).join(',');
    drag = { row: row, grip: grip, y: e.clientY, before: before };
    row.classList.add('is-dragging');
  });
  list.addEventListener('pointermove', function (e) {
    if (!drag) return;
    var dy = e.clientY - drag.y;
    drag.row.style.transform = 'translateY(' + dy + 'px)';
    var rows = Array.prototype.slice.call(list.querySelectorAll('[data-i]'));
    var mid = drag.row.getBoundingClientRect();
    var center = mid.top + mid.height / 2;
    rows.forEach(function (r) {
      if (r === drag.row) return;
      var b = r.getBoundingClientRect(), c = b.top + b.height / 2;
      var idx = rows.indexOf(r), me = rows.indexOf(drag.row);
      if (idx < me && center < c) { list.insertBefore(drag.row, r); reset(e); }
      else if (idx > me && center > c) { list.insertBefore(drag.row, r.nextSibling); reset(e); }
    });
  });
  function reset(e) { drag.y = e.clientY; drag.row.style.transform = ''; }
  function end() {
    if (!drag) return;
    var d = drag; drag = null;
    d.row.classList.remove('is-dragging');
    d.row.style.transform = '';
    var order = Array.prototype.map.call(list.querySelectorAll('[data-i]'), function (r) { return r.dataset.i; }).join(',');
    if (order === d.before) return;
    list.classList.add('is-saving');
    var body = new URLSearchParams({ _csrf: list.dataset.csrf, accion: 'orden', orden: order });
    fetch('/admin/apariencia/carrusel', { method: 'POST', body: body, credentials: 'same-origin' })
      .then(function (r) { location.href = (r.redirected && r.url.indexOf('aviso=guardado') > 0) ? r.url : '/admin/apariencia/carrusel'; })
      .catch(function () { location.reload(); });
  }
  list.addEventListener('pointerup', end);
  list.addEventListener('pointercancel', end);
})();
