// Grife web player front-end.
//
// Drives one server-side game session over HTTP (see sessions.go + web.go). It
// mirrors the console player: per-turn output (with debug() and errors) is
// appended to the page so the full history stays visible, the up/down arrows
// recall past commands, and left/right/Home/End move the cursor within the line
// (native input caret handling).
//
// Safety: game output may contain author-authored markup. We escape everything
// and re-expand only the whitelisted <b>/<i> tags as <strong>/<em>; any other
// text — including <script> — stays escaped (architecture-web.md §5).
(function () {
  'use strict';

  var game = document.body.dataset.game;
  if (!game) return;

  var output = document.getElementById('output');
  var cmd = document.getElementById('cmd');

  // Command history (oldest first). histIdx === -1 means the player is editing a
  // fresh draft; otherwise it is an index into history to show.
  var history = [];
  var histIdx = -1;
  var draft = '';

  var sessionId = null;
  var busy = false;

  // ---- output rendering ----------------------------------------------------

  function escapeHtml(s) {
    return s.replace(/&/g, '&amp;')
            .replace(/</g, '&lt;')
            .replace(/>/g, '&gt;')
            .replace(/"/g, '&quot;')
            .replace(/'/g, '&#39;');
  }

  // renderMarkup escapes the whole string, then re-expands exactly the two
  // whitelisted emphasis tags as real HTML. Everything else stays escaped, so
  // game content cannot inject markup (whitelist rule, architecture-web.md §5).
  function renderMarkup(s) {
    var e = escapeHtml(s);
    e = e.replace(/&lt;b&gt;([\s\S]*?)&lt;\/b&gt;/g, '<strong>$1</strong>');
    e = e.replace(/&lt;i&gt;([\s\S]*?)&lt;\/i&gt;/g, '<em>$1</em>');
    return e;
  }

  function addElement(cls, text, html) {
    var el = document.createElement('div');
    el.className = 'msg ' + cls;
    if (html) {
      el.innerHTML = html;
    } else {
      el.textContent = text;
    }
    output.appendChild(el);
    scrollBottom();
  }

  function addText(text) {
    // Newlines are preserved via white-space: pre-wrap on .msg; only b/i markup
    // is emitted as HTML, the rest stays escaped.
    addElement('text', null, renderMarkup(text));
  }

  function addCommand(line) {
    addElement('cmd', '> ' + line);
  }

  function addDebug(lines) {
    lines.forEach(function (l) {
      addElement('debug', I18n.t('player.debug.prefix') + l);
    });
  }

  function addError(line) {
    addElement('error', I18n.t('player.error.prefix') + line);
  }

  function scrollBottom() {
    // All output lives in the #output frame, which scrolls internally
    // (overflow-y: auto), so scroll that frame — not the document — to its end.
    // This keeps text, debug and error messages visible after every command.
    output.scrollTop = output.scrollHeight;
  }

  // renderTurn draws one bundle and returns true when the game ended.
  function renderTurn(turn) {
    if (turn.debug && turn.debug.length) addDebug(turn.debug);
    if (turn.text) addText(turn.text);
    if (turn.err) addError(turn.err);
    return !!turn.exit;
  }

  // ---- command history (mirrors congrife) ----------------------------------

  function historyUp() {
    if (!history.length) return;
    if (histIdx === -1) {
      draft = cmd.value;
      histIdx = history.length - 1;
    } else if (histIdx > 0) {
      histIdx--;
    }
    cmd.value = history[histIdx];
    cmd.setSelectionRange(cmd.value.length, cmd.value.length);
  }

  function historyDown() {
    if (histIdx === -1) return;
    if (histIdx === history.length - 1) {
      // Past the newest entry: restore the draft the player was typing.
      histIdx = -1;
      cmd.value = draft;
    } else {
      histIdx++;
      cmd.value = history[histIdx];
    }
    cmd.setSelectionRange(cmd.value.length, cmd.value.length);
  }

  // ---- input handling -------------------------------------------------------

  cmd.addEventListener('keydown', function (e) {
    if (busy) return;
    switch (e.key) {
      case 'Enter': e.preventDefault(); submit(); break;
      case 'ArrowUp': e.preventDefault(); historyUp(); break;
      case 'ArrowDown': e.preventDefault(); historyDown(); break;
      // ArrowLeft/ArrowRight/Home/End are handled natively by the input caret.
    }
  });

  // Keep focus on the input so a click elsewhere can't steal the keystrokes.
  output.addEventListener('click', function () { cmd.focus(); });

  function commentLine(line) {
    return /^[ \t]*>/.test(line);
  }

  function submit() {
    var line = cmd.value;
    cmd.value = '';
    histIdx = -1;
    draft = '';
    if (line.trim() !== '') {
      addCommand(line);
    }
    if (commentLine(line)) {
      return; // reviewer comment: shown but never sent to the executor
    }
    if (line.trim() !== '') {
      history.push(line);
    }
    busy = true;
    cmd.disabled = true;
    fetch('/api/sessions/' + sessionId + '/turn', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ command: line })
    }).then(function (res) {
      if (!res.ok) {
        return Promise.reject(new Error('HTTP ' + res.status));
      }
      return res.json();
    }).then(function (turn) {
      busy = false;
      cmd.disabled = false;
      var ended = renderTurn(turn);
      cmd.focus();
      if (ended) {
        disableInput();
      }
    }).catch(function (err) {
      busy = false;
      cmd.disabled = false;
      addError(I18n.t('player.error.server', { msg: err.message }));
      cmd.focus();
    });
  }

  // disableInput ends the session UI once the game has called exit().
  function disableInput() {
    busy = true;
    cmd.disabled = true;
    addElement('text', I18n.t('player.ended'));
  }

  // ---- startup --------------------------------------------------------------

  // Best-effort session cleanup when the page closes.
  window.addEventListener('pagehide', function () {
    if (sessionId) {
      fetch('/api/sessions/' + sessionId, { method: 'DELETE' }).catch(function () {});
    }
  });

  fetch('/api/games/' + encodeURIComponent(game) + '/session', { method: 'POST' })
    .then(function (res) {
      if (!res.ok) {
        return Promise.reject(new Error('HTTP ' + res.status));
      }
      return res.json();
    })
    .then(function (resp) {
      sessionId = resp.session;
      renderTurn(resp.turn);
      cmd.disabled = false;
      cmd.focus();
    })
    .catch(function (err) {
      addError(I18n.t('player.error.start', { msg: err.message }));
    });
})();