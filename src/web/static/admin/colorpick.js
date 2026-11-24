// Campo hex junto a cada selector de color del gestor.
//
// El <input type="color"> nativo no deja escribir un valor en todos los
// navegadores (en Safari/macOS no hay dónde pegar «#07500b»). A cada selector se
// le pone al lado un campo de texto sincronizado en los dos sentidos. El que se
// envía con el formulario sigue siendo el selector (conserva su name), así que el
// servidor no cambia.
//
// Acepta «#07500b», «07500b», «#075» o «075»; el corto se expande a 6 dígitos
// al confirmar. Dispara en el selector los mismos eventos que el selector nativo
// («input» al cambiar, «change» al confirmar), así que las vistas previas en vivo
// (carrusel, editor visual) no se enteran de la diferencia.
(function () {
  'use strict';

  function normalize(s) {
    s = String(s || '').trim().replace(/^#/, '').toLowerCase();
    if (/^[0-9a-f]{3}$/.test(s)) s = s[0] + s[0] + s[1] + s[1] + s[2] + s[2];
    return /^[0-9a-f]{6}$/.test(s) ? '#' + s : '';
  }

  function enhance(color) {
    if (color.dataset.hexReady) return;
    color.dataset.hexReady = '1';

    var hex = document.createElement('input');
    hex.type = 'text';
    hex.className = 'hexin';
    hex.maxLength = 7;
    hex.spellcheck = false;
    hex.autocomplete = 'off';
    hex.setAttribute('autocapitalize', 'off');
    hex.setAttribute('aria-label', 'Color en hexadecimal');
    hex.placeholder = '#000000';
    hex.value = color.value;
    hex.disabled = color.disabled;

    // Dentro de .colorpick sustituye la etiqueta de sólo lectura con el valor.
    var wrap = color.closest('.colorpick');
    if (wrap) {
      var ro = wrap.querySelector('.mono');
      if (ro) ro.remove();
    } else {
      wrap = document.createElement('span');
      wrap.className = 'colorpick';
      color.parentNode.insertBefore(wrap, color);
      wrap.appendChild(color);
    }
    color.insertAdjacentElement('afterend', hex);

    function fromPicker() {
      if (document.activeElement === hex) return; // lo está escribiendo: no pisarlo
      hex.value = color.value;
      hex.classList.remove('bad');
    }
    color.addEventListener('input', fromPicker);
    color.addEventListener('change', fromPicker);

    // Mientras se escribe sólo se aplica un valor completo de 6 dígitos y sólo
    // con «input» (vista previa). «change» —que en el editor visual guarda y
    // redibuja el panel— se manda al confirmar (Enter o salir del campo), para no
    // perder el foco a media captura.
    var dirty = false;
    hex.addEventListener('input', function () {
      var raw = hex.value.trim();
      var full = /^#?[0-9a-fA-F]{6}$/.test(raw) ? normalize(raw) : '';
      hex.classList.toggle('bad', raw !== '' && !/^#?[0-9a-fA-F]{0,6}$/.test(raw));
      if (!full || full === color.value) return;
      color.value = full;
      dirty = true;
      color.dispatchEvent(new Event('input', { bubbles: true }));
    });
    function commit() {
      var v = normalize(hex.value);
      if (v && v !== color.value) {
        color.value = v;
        dirty = true;
        color.dispatchEvent(new Event('input', { bubbles: true }));
      }
      hex.value = color.value;
      hex.classList.remove('bad');
      if (dirty) {
        dirty = false;
        color.dispatchEvent(new Event('change', { bubbles: true }));
      }
    }
    hex.addEventListener('blur', commit);
    // Enter confirma el color, no envía el formulario a medias.
    hex.addEventListener('keydown', function (e) {
      if (e.key === 'Enter') { e.preventDefault(); commit(); }
    });

    // Habilitar/deshabilitar el selector (p. ej. oferta en modo automático)
    // arrastra al campo hex.
    new MutationObserver(function () { hex.disabled = color.disabled; })
      .observe(color, { attributes: true, attributeFilter: ['disabled'] });
  }

  function scan(root) {
    (root || document).querySelectorAll('input[type=color]').forEach(enhance);
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', function () { scan(); });
  else scan();

  // Selectores que se crean después (recortador de imágenes, editor visual).
  new MutationObserver(function (muts) {
    muts.forEach(function (m) {
      m.addedNodes.forEach(function (n) {
        if (n.nodeType !== 1) return;
        if (n.matches('input[type=color]')) enhance(n);
        else scan(n);
      });
    });
  }).observe(document.documentElement, { childList: true, subtree: true });

  window.NSColorPick = { scan: scan };
})();
