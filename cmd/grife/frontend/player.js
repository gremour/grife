// Grife desktop (Wails) front-end.
//
// Drives the shared web core (internal/web) over Wails bindings instead of the
// HTTP fetch used by the browser player (cmd/server/assets/player.js): the game
// list comes from window.go.main.App.Library(), and each session from Start /
// Turn / End. The rendering — per-turn output, escaped with the whitelisted
// <b>/<i> markup, command history, exit-terminality — mirrors the web player
// exactly, because both sit on the same TurnBundle shape.
//
// Security: game output may carry author-authored markup. We escape everything
// and re-expand only the whitelisted <b>/<i> tags; library metadata is inserted
// as text, never as HTML (architecture-web.md §5).
(function () {
  'use strict';

  var bindings = window.go && window.go.main && window.go.main.App;
  if (!bindings) return;

  var output = document.getElementById('output');
  var cmd = document.getElementById('cmd');
  var libraryPage = document.getElementById('library');
  var playerPage = document.getElementById('player');
  var backnav = document.getElementById('backnav');
  var viewTitle = document.getElementById('view-title');
  var gamelist = document.getElementById('gamelist');

  var sessionId = null;
  var gameEnded = false;
  var history = [];
  var histIdx = -1;
  var draft = '';
  var busy = false;

  // ---- escaping / markup (mirrors the web player) ---------------------------

  function escapeHtml(s) {
    return s.replace(/&/g, '&amp;')
            .replace(/</g, '&lt;')
            .replace(/>/g, '&gt;')
            .replace(/"/g, '&quot;')
            .replace(/'/g, '&#39;');
  }

  // renderMarkup escapes first, then re-expands exactly the two whitelisted
  // emphasis tags; everything else stays escaped (whitelist rule §5).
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
    addElement('text', null, renderMarkup(text));
  }

  function addCommand(line) {
    addElement('cmd', '> ' + line);
  }

  function addDebug(lines) {
    lines.forEach(function (l) {
      addElement('debug', '[DEBUG] ' + l);
    });
  }

  function addError(line) {
    addElement('error', '[ERROR] ' + line);
  }

  function scrollBottom() {
    output.scrollTop = output.scrollHeight;
  }

  // renderTurn draws one bundle into the #output frame and returns whether the
  // game ended.
  function renderTurn(turn) {
    if (turn.debug && turn.debug.length) addDebug(turn.debug);
    if (turn.text) addText(turn.text);
    if (turn.err) addError(turn.err);
    return !!turn.exit;
  }

  // ---- library --------------------------------------------------------------

  function cell(cls, text) {
    var td = document.createElement('td');
    if (cls) td.className = cls;
    td.textContent = text;
    return td;
  }

  function renderLibrary(games) {
    document.getElementById('library-count').textContent =
      games.length + ' game' + (games.length === 1 ? '' : 's');
    gamelist.innerHTML = '';
    if (!games.length) {
      var row = document.createElement('tr');
      var col = document.createElement('td');
      col.colSpan = 7;
      col.className = 'empty';
      col.textContent = 'No games in the library. Point grife at a folder with .grifegm files (-games).';
      row.appendChild(col);
      gamelist.appendChild(row);
      return;
    }
    games.forEach(function (g) {
      var tr = document.createElement('tr');
      tr.appendChild(cell('title', g.title));
      tr.appendChild(cell('', g.author));
      tr.appendChild(cell('ver', g.version || '—'));
      tr.appendChild(cell('extra', g.extra || '—'));
      tr.appendChild(cell('desc', g.desc || '—'));
      var tags = document.createElement('td');
      if (g.tags && g.tags.length) {
        var ul = document.createElement('ul');
        ul.className = 'tags';
        g.tags.forEach(function (t) {
          var li = document.createElement('li');
          li.textContent = t;
          ul.appendChild(li);
        });
        tags.appendChild(ul);
      } else {
        tags.textContent = '—';
      }
      tr.appendChild(tags);
      var play = document.createElement('td');
      play.className = 'play-col';
      var btn = document.createElement('button');
      btn.className = 'btn';
      btn.type = 'button';
      btn.textContent = 'Play';
      btn.addEventListener('click', function () { playGame(g.name); });
      play.appendChild(btn);
      tr.appendChild(play);
      gamelist.appendChild(tr);
    });
  }

  // ---- player lifecycle -----------------------------------------------------

  function backToLibrary() {
    if (sessionId) bindings.End(sessionId);
    sessionId = null;
    gameEnded = false;
    playerPage.hidden = true;
    libraryPage.hidden = false;
    backnav.hidden = true;
    viewTitle.textContent = 'game library';
  }
  document.getElementById('backbtn').addEventListener('click', backToLibrary);

  function playGame(name) {
    busy = true;
    bindings.Start(name).then(function (resp) {
      busy = false;
      sessionId = resp.session;
      viewTitle.textContent = name;
      libraryPage.hidden = true;
      playerPage.hidden = false;
      backnav.hidden = false;
      output.innerHTML = '';
      gameEnded = renderTurn(resp.turn);
      if (gameEnded) {
        disableInput();
      } else {
        // The input starts disabled (index.html); enable it now that a session
        // is live, so the player can type its first command.
        cmd.disabled = false;
        cmd.focus();
      }
    }).catch(function (err) {
      busy = false;
      addError('failed to start game: ' + err.message);
    });
  }

  // ---- input handling (mirrors the web player / congrife) -------------------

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
      histIdx = -1;
      cmd.value = draft;
    } else {
      histIdx++;
      cmd.value = history[histIdx];
    }
    cmd.setSelectionRange(cmd.value.length, cmd.value.length);
  }

  cmd.addEventListener('keydown', function (e) {
    if (busy) return;
    switch (e.key) {
      case 'Enter': e.preventDefault(); submit(); break;
      case 'ArrowUp': e.preventDefault(); historyUp(); break;
      case 'ArrowDown': e.preventDefault(); historyDown(); break;
    }
  });

  output.addEventListener('click', function () { cmd.focus(); });

  function submit() {
    var line = cmd.value;
    cmd.value = '';
    histIdx = -1;
    draft = '';
    if (line.trim() !== '') {
      addCommand(line);
    }
    if (/^[ \t]*>/.test(line)) {
      return; // reviewer comment: shown but never sent to the executor
    }
    if (line.trim() !== '') {
      history.push(line);
    }
    busy = true;
    cmd.disabled = true;
    bindings.Turn(sessionId, line).then(function (turn) {
      busy = false;
      cmd.disabled = false;
      var ended = renderTurn(turn);
      if (ended) disableInput(); else cmd.focus();
    }).catch(function (err) {
      busy = false;
      cmd.disabled = false;
      addError('server error: ' + err.message);
      cmd.focus();
    });
  }

  function disableInput() {
    busy = true;
    cmd.disabled = true;
    addElement('text', '— the game has ended —');
  }

  // ---- startup --------------------------------------------------------------

  bindings.Library().then(renderLibrary).catch(function (err) {
    document.getElementById('library-count').textContent = 'failed to load the library: ' + err.message;
  });
})();