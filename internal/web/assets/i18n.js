// Grife front-end i18n helper (shared by the web player and the desktop Wails
// client; served from internal/web so both use one source).
//
// The catalog is produced by the i18n Go package: { languages:[{code,name}],
// default:"en", dicts:{ code: { key: message } } }. A message is either a plain
// string or a plural map keyed by CLDR category ("one"/"few"/"many"/"other")
// for text that depends on a count. Language is chosen from localStorage
// (key "grife.lang") or the catalog default, and switching applies instantly —
// no reload.
//
// Elements are translated declaratively:
//   data-i18n="key"                    -> textContent = t("key")
//   data-i18n="lib.count" data-count=3 -> textContent = t("lib.count",{n:3})
//   data-i18n-attr="placeholder:player.command.placeholder;aria-label:foo"
//                                     -> set those attributes
// Dynamic strings call I18n.t("key", {msg: ...}) from the player script.
(function (global) {
  'use strict';

  var STORAGE_KEY = 'grife.lang';
  var catalog = null;
  var current = 'en';

  // loadSaved picks the active language: a saved one if it still exists in the
  // catalog, else the catalog default, else English.
  function loadSaved() {
    var saved = null;
    try { saved = global.localStorage.getItem(STORAGE_KEY); } catch (e) {}
    if (saved && catalog && catalog.dicts[saved]) return saved;
    var def = catalog && catalog.default;
    if (def && catalog && catalog.dicts[def]) return def;
    return 'en';
  }

  function init(c) {
    catalog = c;
    current = loadSaved();
    return current;
  }

  function currentLang() { return current; }

  // plural selects the right message category for n using the browser's CLDR
  // support (Intl.PluralRules), falling back to "other" then "one".
  function pluralValue(msg, n) {
    var cat = 'other';
    try { cat = new Intl.PluralRules(current).select(n); } catch (e) {}
    if (msg[cat] != null) return msg[cat];
    if (msg.other != null) return msg.other;
    if (msg.one != null) return msg.one;
    return '';
  }

  // t returns the translated message for key, substituting {name} placeholders
  // from vars. Returns the key itself when unknown.
  function t(key, vars) {
    if (!catalog) return key;
    var dict = catalog.dicts[current];
    var msg = dict && dict[key];
    if (msg && typeof msg === 'object') {
      var n = (vars && vars.n != null) ? vars.n : 1;
      msg = pluralValue(msg, n);
    }
    if (msg == null) return key;
    if (!vars) return String(msg);
    return String(msg).replace(/\{(\w+)\}/g, function (_, name) {
      return vars[name] != null ? vars[name] : '{' + name + '}';
    });
  }

  function apply() {
    if (!catalog) return;
    var doc = global.document;
    doc.documentElement.lang = current;
    doc.querySelectorAll('[data-i18n]').forEach(function (el) {
      var vars = null;
      if (el.hasAttribute('data-count')) {
        vars = { n: Number(el.getAttribute('data-count')) || 0 };
      }
      el.textContent = t(el.getAttribute('data-i18n'), vars);
    });
    doc.querySelectorAll('[data-i18n-attr]').forEach(function (el) {
      var spec = el.getAttribute('data-i18n-attr');
      spec.split(';').forEach(function (pair) {
        var i = pair.indexOf(':');
        if (i < 0) return;
        el.setAttribute(pair.slice(0, i), t(pair.slice(i + 1)));
      });
    });
  }

  function setLanguage(code) {
    if (!catalog || !catalog.dicts[code]) return;
    current = code;
    try { global.localStorage.setItem(STORAGE_KEY, code); } catch (e) {}
    apply();
    global.document.dispatchEvent(new Event('languagechange'));
  }

  // setupSelect populates a <select> with the available languages and wires it
  // to switch the active language on change.
  function setupSelect(sel) {
    if (!sel || !catalog) return;
    catalog.languages.forEach(function (l) {
      var o = document.createElement('option');
      o.value = l.code;
      o.textContent = l.name;
      sel.appendChild(o);
    });
    sel.value = current;
    sel.addEventListener('change', function () { setLanguage(sel.value); });
  }

  global.I18n = {
    init: init,
    current: currentLang,
    t: t,
    apply: apply,
    setLanguage: setLanguage,
    setupSelect: setupSelect
  };
})(window);