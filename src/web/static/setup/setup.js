// Asistente de bienvenida de una instancia nstore (ver src/setup):
// bienvenida → código de activación → cuenta del superadministrador.
(function () {
  'use strict'
  var $ = function (id) { return document.getElementById(id) }
  var app = $('app')

  function paso(n) {
    ['paso1', 'paso2', 'paso3', 'paso4'].forEach(function (id, i) { $(id).classList.toggle('hidden', i + 1 !== n) })
    var marcas = n === 4 ? 3 : n
    ;['s1', 's2', 's3'].forEach(function (id, i) { $(id).classList.toggle('on', i < marcas) })
    if (n === 2) setTimeout(function () { $('codigo').focus() }, 30)
    if (n === 3) setTimeout(function () { $('nombre').focus() }, 30)
  }

  function error(id, msg) {
    var el = $(id)
    el.textContent = msg || ''
    el.classList.toggle('hidden', !msg)
  }

  function post(url, body) {
    return fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Nstore-Setup': '1' },
      body: JSON.stringify(body)
    }).then(function (r) {
      return r.json().then(function (d) {
        if (!r.ok || !d.ok) throw new Error((d && d.message) || 'No se pudo completar.')
        return d
      })
    })
  }

  // NST-XXXX-XXXX mientras se escribe.
  $('codigo').addEventListener('input', function (e) {
    var raw = e.target.value.toUpperCase().replace(/[^A-Z0-9]/g, '')
    if (raw.indexOf('NST') === 0) raw = raw.slice(3)
    raw = raw.slice(0, 8)
    e.target.value = raw.length ? 'NST-' + raw.slice(0, 4) + (raw.length > 4 ? '-' + raw.slice(4) : '') : ''
  })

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
    post('/_setup/activar', { codigo: codigo, nfact_url: $('nfact').value.trim() }).then(function (d) {
      var s = d.store || {}
      var t = $('tienda')
      t.textContent = ''
      var b = document.createElement('b'); b.textContent = s.name || 'Tu tienda'; t.appendChild(b)
      if (s.public_url) {
        var a = document.createElement('a'); a.href = s.public_url; a.textContent = s.public_url; a.target = '_blank'; a.rel = 'noopener'
        t.appendChild(a)
      }
      t.classList.remove('hidden')
      paso(3)
    }).catch(function (err) {
      error('error', err.message)
      btn.disabled = false
      btn.textContent = 'Activar tienda'
    })
  })

  $('form3').addEventListener('submit', function (e) {
    e.preventDefault()
    error('error3', '')
    if ($('password').value !== $('password2').value) { error('error3', 'Las contraseñas no coinciden.'); return }
    if ($('password').value.length < 10) { error('error3', 'La contraseña debe tener al menos 10 caracteres.'); return }
    var btn = $('crear')
    btn.disabled = true
    btn.textContent = 'Creando…'
    post('/_setup/account', {
      nombre: $('nombre').value.trim(), email: $('email').value.trim(),
      password: $('password').value, password2: $('password2').value
    }).then(function (d) {
      window.location.href = d.redirect || '/admin'
    }).catch(function (err) {
      error('error3', err.message)
      btn.disabled = false
      btn.textContent = 'Crear cuenta y entrar'
    })
  })

  if (app.getAttribute('data-activated') === '1') paso(app.getAttribute('data-cuenta') === '1' ? 3 : 4)
})()
