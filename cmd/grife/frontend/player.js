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
  var pickerPage = document.getElementById('picker');
  var backnav = document.getElementById('backnav');
  var viewTitle = document.getElementById('view-title');
  var gamelist = document.getElementById('gamelist');

  // folder picker elements
  var pickerPath = document.getElementById('picker-path');
  var pickerDirs = document.getElementById('picker-dirs');
  var pickerStatus = document.getElementById('picker-status');
  var pickerUp = document.getElementById('picker-up');
  var pickerSelect = document.getElementById('picker-select');
  var pickerCancel = document.getElementById('picker-cancel');

  var sessionId = null;
  var gameEnded = false;
  var history = [];
  var histIdx = -1;
  var draft = '';
  var busy = false;
  var gameTitle = '';

  // folder-picker state
  var currentPath = '';
  var currentParent = '';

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
      col.textContent = 'No games in the library. Choose a folder with .grifegm files, or pass -games on the command line.';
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

  // ---- views ----------------------------------------------------------------

  // showView reveals exactly one of the library / player / picker sections and
  // adjusts the header (back button + title) for it.
  function showView(name) {
    libraryPage.hidden = (name !== 'library');
    playerPage.hidden = (name !== 'player');
    pickerPage.hidden = (name !== 'picker');
    backnav.hidden = (name === 'library');
    if (name === 'library') viewTitle.textContent = 'game library';
    else if (name === 'picker') viewTitle.textContent = 'choose game folder';
    else viewTitle.textContent = gameTitle;
  }

  function backToLibrary() {
    if (sessionId) bindings.End(sessionId);
    sessionId = null;
    gameEnded = false;
    gameTitle = '';
    showView('library');
  }
  document.getElementById('backbtn').addEventListener('click', backToLibrary);

  function playGame(name) {
    busy = true;
    bindings.Start(name).then(function (resp) {
      busy = false;
      sessionId = resp.session;
      gameTitle = name;
      showView('player');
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

  // ---- in-app folder picker -------------------------------------------------

  function refreshLibraryDir() {
    bindings.LibraryDir().then(function (d) {
      document.getElementById('library-dir-path').textContent = d || '';
    });
  }

  function showPicker(viewBtn) {
    showView('picker');
    // Start browsing from the current library folder.
    bindings.LibraryDir().then(function (d) { listDir(d || ''); })
      .catch(function (err) { setPickerStatus('error: ' + err.message); });
  }

  function setPickerStatus(s) { pickerStatus.textContent = s; }

  function listDir(path) {
    if (!path) { setPickerStatus('no folder'); return; }
    setPickerStatus('loading…');
    bindings.ListDir(path).then(renderDirListing)
      .catch(function (err) { setPickerStatus('error: ' + err.message); });
  }

  function renderDirListing(listing) {
    currentPath = listing.path;
    currentParent = listing.parent;
    pickerPath.value = currentPath;
    pickerDirs.innerHTML = '';
    if (listing.dirs.length) {
      listing.dirs.forEach(function (d) {
        var li = document.createElement('li');
        var btn = document.createElement('button');
        btn.type = 'button';
        btn.className = 'dir';
        btn.textContent = d.name + '/';
        btn.addEventListener('click', function () { listDir(d.path); });
        li.appendChild(btn);
        pickerDirs.appendChild(li);
      });
    } else {
      var li = document.createElement('li');
      li.className = 'empty';
      li.textContent = '(no subfolders)';
      pickerDirs.appendChild(li);
    }
    pickerUp.disabled = !currentParent;
    pickerSelect.disabled = false;
    setPickerStatus(currentPath);
  }

  function confirmFolder() {
    var target = (pickerPath.value && pickerPath.value.trim()) ? pickerPath.value.trim() : currentPath;
    pickerSelect.disabled = true;
    setPickerStatus('loading…');
    bindings.SetLibrary(target).then(function (games) {
      renderLibrary(games);
      refreshLibraryDir();
      showView('library');
    }).catch(function (err) {
      pickerSelect.disabled = false;
      setPickerStatus('error: ' + err.message);
    });
  }

  // Enter jumps straight to the typed path.
  pickerPath.addEventListener('keydown', function (e) {
    if (e.key === 'Enter') { e.preventDefault(); listDir(pickerPath.value.trim()); }
  });
  pickerUp.addEventListener('click', function () { if (currentParent) listDir(currentParent); });
  pickerSelect.addEventListener('click', confirmFolder);
  pickerCancel.addEventListener('click', function () { backToLibrary(); });
  document.getElementById('pickbtn').addEventListener('click', showPicker);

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
  refreshLibraryDir();
})();