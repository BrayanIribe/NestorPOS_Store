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
