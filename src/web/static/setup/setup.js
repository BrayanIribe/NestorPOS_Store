// Asistente de bienvenida de una instancia nstore sin activar (ver src/setup).
(function () {
  'use strict'
  var $ = function (id) { return document.getElementById(id) }
  var app = $('app')

  function paso(n) {
    ['paso1', 'paso2', 'paso3'].forEach(function (id, i) { $(id).classList.toggle('hidden', i + 1 !== n) })
    ;['s1', 's2', 's3'].forEach(function (id, i) { $(id).classList.toggle('on', i < n) })
    if (n === 2) setTimeout(function () { $('codigo').focus() }, 30)
  }

  // NST-XXXX-XXXX mientras se escribe: mayúsculas, sin caracteres ajenos al
  // alfabeto del código, guiones puestos solos.
  $('codigo').addEventListener('input', function (e) {
    var raw = e.target.value.toUpperCase().replace(/[^A-Z0-9]/g, '')
    if (raw.indexOf('NST') === 0) raw = raw.slice(3)
    raw = raw.slice(0, 8)
    var out = 'NST-' + raw.slice(0, 4) + (raw.length > 4 ? '-' + raw.slice(4) : '')
    e.target.value = raw.length ? out : ''
  })

  function error(id, msg) {
    var el = $(id)
    el.textContent = msg || ''
    el.classList.toggle('hidden', !msg)
  }

  $('ir2').addEventListener('click', function () { paso(2) })
  $('volver').addEventListener('click', function () { paso(1) })

  $('form').addEventListener('submit', function (e) {
    e.preventDefault()
    error('error', '')
    var codigo = $('codigo').value.trim()
    if (codigo.replace(/[^A-Z0-9]/g, '').length !== 11) {
      error('error', 'El código debe tener la forma NST-XXXX-XXXX.')
      return
    }
    var btn = $('activar')
    btn.disabled = true
    btn.textContent = 'Activando…'
    fetch('/_setup/activar', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Nstore-Setup': '1' },
      body: JSON.stringify({ codigo: codigo, nfact_url: $('nfact').value.trim() })
    }).then(function (r) {
      return r.json().then(function (d) { return { ok: r.ok, d: d } })
    }).then(function (res) {
      if (!res.ok || !res.d.ok) throw new Error((res.d && res.d.message) || 'No se pudo activar.')
      var s = res.d.store || {}
      var t = $('tienda')
      t.textContent = ''
      var b = document.createElement('b'); b.textContent = s.name || 'Tu tienda'; t.appendChild(b)
      if (s.public_url) {
        var a = document.createElement('a'); a.href = s.public_url; a.textContent = s.public_url; a.target = '_blank'; a.rel = 'noopener'
        t.appendChild(a)
      }
      t.classList.remove('hidden')
      paso(3)
      $('k1').className = 'done'
      seguir()
    }).catch(function (err) {
      error('error', err.message)
      btn.disabled = false
      btn.textContent = 'Activar tienda'
    })
  })

  // Avance de la primera copia: se pregunta cada segundo hasta que la instancia
  // reporta una revisión aplicada.
  var intentos = 0
  function seguir() {
    $('k2').className = 'run'
    fetch('/_setup/estado', { cache: 'no-store' }).then(function (r) { return r.json() }).then(function (d) {
      var p = d.progress || {}
      if (p.products != null) $('cuenta').textContent = ' · ' + p.products + ' producto(s)'
      if (p.nfact_rev > 0) {
        $('k2').className = 'done'
        $('k3').className = 'done'
        $('t3').textContent = 'Tu tienda está lista'
        $('p3').textContent = 'A partir de ahora se actualiza sola con lo que cambies en el panel.'
        $('ver').classList.remove('hidden')
        return
      }
      if (p.last_error && intentos > 5) error('error3', 'La copia está tardando: ' + p.last_error)
      if (++intentos < 600) setTimeout(seguir, 1000)
    }).catch(function () { setTimeout(seguir, 2000) })
  }

  if (app.getAttribute('data-activated') === '1') { paso(3); $('k1').className = 'done'; seguir() }
})()
