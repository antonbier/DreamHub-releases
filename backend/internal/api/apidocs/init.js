// Starts the API reference. The description of /api/v1 is behind the profile
// session like every other route, so it is fetched here with the session the
// web UI already holds (localStorage "dreamhub.profile"); nothing leaves the box.
(function () {
  var app = document.getElementById('app')
  function say(html) {
    app.innerHTML = '<div style="font:16px system-ui,sans-serif;max-width:40em;margin:4em auto;padding:0 1em">' + html + '</div>'
  }
  var token = ''
  try { token = localStorage.getItem('dreamhub.profile') || '' } catch (e) {}
  var headers = token ? { 'X-DreamHub-Profile': token } : {}
  fetch('/api/v1/openapi.json', { headers: headers })
    .then(function (r) {
      if (!r.ok) { throw new Error(String(r.status)) }
      return r.json()
    })
    .then(function (spec) {
      app.innerHTML = ''
      window.Scalar.createApiReference('#app', {
        content: spec,
        hideClientButton: true,
        telemetry: false,
        withDefaultFonts: false, // system fonts: no request to a font server
        showDeveloperTools: 'never',
        // A reference only: no "send request" button. Changing calls are two-step (plan, then apply with the
        // confirmation of the person) and need the CSRF header; the page does not offer a way around that.
        hideTestRequestButton: true,
        agent: { disabled: true },
        servers: [{ url: location.origin }]
      })
    })
    .catch(function (e) {
      say('<h1>DreamHub API</h1><p>The description could not be loaded (' + e.message +
        '). Sign in to <a href="/">DreamHub</a> first, then reload this page.</p>' +
        '<p>Raw description: <a href="/api/v1/openapi.json">/api/v1/openapi.json</a></p>')
    })
})()
