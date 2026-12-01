// Applies the saved theme before the page draws, so it opens in its own
// colors. It mirrors resolveTheme in src/model/themes.ts; the app keeps the
// attributes current once it starts.
;(function () {
  var light = ['paper', 'classic']
  var dark = ['ember', 'graphite', 'slate']
  var prefs = {}
  try {
    prefs = JSON.parse(localStorage.getItem('agent-desk:view') || '{}') || {}
  } catch (e) {
    prefs = {}
  }
  var mode = prefs.theme === 'light' || prefs.theme === 'dark' ? prefs.theme : window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
  var id = mode === 'dark' ? (dark.indexOf(prefs.darkTheme) >= 0 ? prefs.darkTheme : dark[0]) : light.indexOf(prefs.lightTheme) >= 0 ? prefs.lightTheme : light[0]
  document.documentElement.setAttribute('data-theme', id)
  document.documentElement.setAttribute('data-mode', mode)
})()
