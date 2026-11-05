// Editor de imagen genérico del gestor (el mismo del carrusel, para cualquier campo).
//
//   <input type="file" data-imged data-imged-w="1200" data-imged-h="630"
//          data-imged-format="image/jpeg" data-imged-transparent data-imged-preview="#sel">
//
// Al elegir el archivo se abre el modal sobre un cuadro con la proporción exacta:
// arrastrar, zoom (deslizador y rueda), llenar / completa / centrar y color de
// relleno (o transparente). Al aplicar, el navegador genera la imagen final a la
// medida pedida y la pone en el mismo <input>: el servidor recibe ya el recorte.
(function () {
  'use strict';
  var inputs = document.querySelectorAll('input[type=file][data-imged]');

  var ov = document.createElement('div');
  ov.className = 'imged';
  ov.hidden = true;
  ov.setAttribute('role', 'dialog');
  ov.setAttribute('aria-modal', 'true');
  ov.innerHTML =
    '<div class="imged__box">' +
    '<div class="imged__head"><b>Acomoda la imagen</b><small class="muted">Arrastra para moverla; usa el zoom para acercarla o alejarla.</small></div>' +
    '<div class="imged__frame imged__frame--gen"><img alt="" draggable="false"></div>' +
    '<div class="imged__tools">' +
    '<label class="imged__zoom">Zoom<input type="range" min="0" max="1000" value="0"></label>' +
    '<button type="button" class="btn small" data-fit="cover">Llenar el cuadro</button>' +
    '<button type="button" class="btn small" data-fit="contain">Completa</button>' +
    '<button type="button" class="btn small" data-center>Centrar</button>' +
    '<label class="imged__bg">Relleno<input type="color" value="#ffffff"></label>' +
    '<label class="check imged__transp"><input type="checkbox"> Transparente</label>' +
    '</div>' +
    '<p class="small muted" data-hint></p>' +
    '<div class="imged__foot"><button type="button" class="btn small" data-cancel>Cancelar</button><button type="button" class="btn primary" data-apply>Aplicar</button></div>' +
    '</div>';
  document.body.appendChild(ov);
  var frame = ov.querySelector('.imged__frame'), img = frame.querySelector('img');
  var zoom = ov.querySelector('input[type=range]'), bg = ov.querySelector('input[type=color]');
  var transp = ov.querySelector('.imged__transp input'), transpBox = ov.querySelector('.imged__transp');
  var st = null;

  function clamp() {
    var dw = st.nw * st.s, dh = st.nh * st.s;
    st.tx = dw >= st.W ? Math.min(0, Math.max(st.W - dw, st.tx)) : Math.min(st.W - dw, Math.max(0, st.tx));
    st.ty = dh >= st.H ? Math.min(0, Math.max(st.H - dh, st.ty)) : Math.min(st.H - dh, Math.max(0, st.ty));
  }
  function paint() {
    clamp();
    img.style.left = st.tx + 'px'; img.style.top = st.ty + 'px';
    img.style.width = (st.nw * st.s) + 'px'; img.style.height = (st.nh * st.s) + 'px';
    frame.style.background = transp.checked ? 'repeating-conic-gradient(#e5e7eb 0 25%, #fff 0 50%) 0 0/16px 16px' : bg.value;
    zoom.value = Math.round(1000 * Math.log(st.s / st.sMin) / Math.log(st.sMax / st.sMin));
  }
  function setScale(s, ax, ay) {
    s = Math.min(st.sMax, Math.max(st.sMin, s));
    if (ax === undefined) { ax = st.W / 2; ay = st.H / 2; }
    st.tx = ax - (ax - st.tx) * (s / st.s); st.ty = ay - (ay - st.ty) * (s / st.s); st.s = s;
    paint();
  }
  function fit(mode) {
    var cover = Math.max(st.W / st.nw, st.H / st.nh), contain = Math.min(st.W / st.nw, st.H / st.nh);
    st.s = mode === 'contain' ? contain : cover;
    st.tx = (st.W - st.nw * st.s) / 2; st.ty = (st.H - st.nh * st.s) / 2;
    paint();
  }
  function open(input, file) {
    var w = parseInt(input.dataset.imgedW, 10) || 1200, h = parseInt(input.dataset.imgedH, 10) || 630;
    st = { input: input, file: file, outW: w, outH: h };
    frame.style.aspectRatio = w + ' / ' + h;
    // Que quepa con sus botones en una laptop: el alto se topa a ~58% de la pantalla
    // (el ancho se ajusta para conservar la proporción exacta del recorte).
    frame.style.maxWidth = 'min(' + (w / h < 1.2 ? '420px, ' : '') + '100%, calc(58vh * ' + (w / h).toFixed(4) + '))';
    frame.style.marginInline = 'auto';
    transpBox.hidden = !input.hasAttribute('data-imged-transparent');
    transp.checked = input.hasAttribute('data-imged-transparent');
    ov.querySelector('[data-hint]').textContent = input.dataset.imgedHint || '';
    ov.hidden = false;
    document.body.classList.add('modal-open');
    img.onload = function () {
      var r = frame.getBoundingClientRect();
      st.W = r.width; st.H = r.height; st.nw = img.naturalWidth; st.nh = img.naturalHeight;
      st.sMin = Math.min(st.W / st.nw, st.H / st.nh) * 0.5; st.sMax = Math.max(st.W / st.nw, st.H / st.nh) * 4;
      fit(input.hasAttribute('data-imged-transparent') ? 'contain' : 'cover');
    };
    img.src = URL.createObjectURL(file);
  }
  function close(keep) {
    if (st && !keep) { var dt = new DataTransfer(); st.input.files = dt.files; }
    ov.hidden = true;
    document.body.classList.remove('modal-open');
    st = null;
  }
  function apply() {
    var s = st, k = s.outW / s.W;
    var cv = document.createElement('canvas'); cv.width = s.outW; cv.height = s.outH;
    var ctx = cv.getContext('2d');
    var fmt = s.input.dataset.imgedFormat === 'image/png' || transp.checked ? 'image/png' : 'image/jpeg';
    if (!transp.checked) { ctx.fillStyle = bg.value; ctx.fillRect(0, 0, s.outW, s.outH); }
    ctx.imageSmoothingQuality = 'high';
    ctx.drawImage(img, s.tx * k, s.ty * k, s.nw * s.s * k, s.nh * s.s * k);
    cv.toBlob(function (blob) {
      var out = new File([blob], 'imagen.' + (fmt === 'image/png' ? 'png' : 'jpg'), { type: fmt });
      var dt = new DataTransfer(); dt.items.add(out); s.input.files = dt.files;
      var pv = s.input.dataset.imgedPreview && document.querySelector(s.input.dataset.imgedPreview);
      if (pv) { pv.src = URL.createObjectURL(out); pv.hidden = false; }
      close(true);
      // Para quien sube por su cuenta (editor visual): la imagen ya recortada.
      s.input.dispatchEvent(new CustomEvent('imged:done', { detail: out }));
    }, fmt, 0.9);
  }

  function attach(input) {
    input.addEventListener('change', function () {
      var f = input.files[0];
      if (!f || !/^image\//.test(f.type) || (st && st.input === input)) return;
      open(input, f);
    });
  }
  inputs.forEach(attach);
  window.ImgEd = { attach: attach }; // campos creados después (editor visual)
  var drag = null;
  frame.addEventListener('pointerdown', function (e) {
    if (!st) return;
    e.preventDefault(); frame.setPointerCapture(e.pointerId);
    drag = { x: e.clientX, y: e.clientY, tx: st.tx, ty: st.ty };
  });
  frame.addEventListener('pointermove', function (e) {
    if (!drag) return;
    st.tx = drag.tx + (e.clientX - drag.x); st.ty = drag.ty + (e.clientY - drag.y); paint();
  });
  ['pointerup', 'pointercancel'].forEach(function (t) { frame.addEventListener(t, function () { drag = null; }); });
  frame.addEventListener('wheel', function (e) {
    if (!st) return;
    e.preventDefault();
    var r = frame.getBoundingClientRect();
    setScale(st.s * Math.exp(-e.deltaY * 0.0015), e.clientX - r.left, e.clientY - r.top);
  }, { passive: false });
  zoom.addEventListener('input', function () { setScale(st.sMin * Math.pow(st.sMax / st.sMin, zoom.value / 1000)); });
  ov.querySelectorAll('[data-fit]').forEach(function (b) { b.addEventListener('click', function () { fit(b.getAttribute('data-fit')); }); });
  ov.querySelector('[data-center]').addEventListener('click', function () {
    st.tx = (st.W - st.nw * st.s) / 2; st.ty = (st.H - st.nh * st.s) / 2; paint();
  });
  bg.addEventListener('input', function () { if (st) { transp.checked = false; paint(); } });
  transp.addEventListener('change', function () { if (st) paint(); });
  ov.querySelector('[data-cancel]').addEventListener('click', function () { close(false); });
  ov.querySelector('[data-apply]').addEventListener('click', apply);
  document.addEventListener('keydown', function (e) { if (st && e.key === 'Escape') close(false); });
})();
