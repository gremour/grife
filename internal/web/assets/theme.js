// Grife front-end theme helper (shared by the web player and the desktop Wails
// client; served from internal/web so both use one source).
//
// Theme is a CSS-variable switch driven by data-theme on <html>. The stylesheet
// (style.css) declares the full set of variables for the default (dark) theme
// and re-declares them under `:root[data-theme="light"]`. This script only keeps
// the choice (localStorage key "grife.theme": "dark" | "light"), applies it to
// <html> up front, and wires a <select> so the user can switch — instantly, no
// reload. Theme persists per-machine (same key for web and desktop), matching
// the language selector's behaviour.
(function (global) {
  'use strict';

  var STORAGE_KEY = 'grife.theme';
  var THEMES = ['dark', 'light'];

  function readSaved() {
    var saved = null;
    try { saved = global.localStorage.getItem(STORAGE_KEY); } catch (e) {}
    if (THEMES.indexOf(saved) !== -1) return saved;
    return 'dark'; // default; light adopted only on explicit choice
  }

  function apply(theme) {
    global.document.documentElement.setAttribute('data-theme', theme);
  }

  // init reads the saved theme (immediately, before paint) and applies it.
  function init() {
    apply(readSaved());
    return readSaved();
  }

  function current() { return readSaved(); }

  function set(theme) {
    if (THEMES.indexOf(theme) === -1) return;
    try { global.localStorage.setItem(STORAGE_KEY, theme); } catch (e) {}
    apply(theme);
    global.document.dispatchEvent(new Event('themechange'));
  }

  // setupSelect populates a <select> with the theme options and wires switching.
  // Labels come from the i18n catalog via I18n.t (loaded separately); fall back
  // to English if I18n is unavailable. Option labels are re-translated on the
  // i18n "languagechange" event, so switching language never leaves them stale.
  function labelFor(t) {
    return global.I18n ? global.I18n.t('theme.' + t) : (t === 'dark' ? 'Dark' : 'Light');
  }

  function relabelOptions(sel) {
    if (!sel) return;
    for (var i = 0; i < sel.options.length; i++) {
      sel.options[i].textContent = labelFor(sel.options[i].value);
    }
  }

  function setupSelect(sel) {
    if (!sel) return;
    THEMES.forEach(function (t) {
      var o = document.createElement('option');
      o.value = t;
      o.textContent = labelFor(t);
      sel.appendChild(o);
    });
    sel.value = current();
    sel.addEventListener('change', function () { set(sel.value); });
    if (global.I18n) {
      // The i18n helper dispatches "languagechange" on document with bubbles:
      // false, so listen there, not on window.
      global.document.addEventListener('languagechange', function () { relabelOptions(sel); });
    }
    sel.themeRelabel = relabelOptions; // expose for testing/manual refresh
  }

  global.Theme = {
    init: init,
    current: current,
    set: set,
    setupSelect: setupSelect
  };
})(window);