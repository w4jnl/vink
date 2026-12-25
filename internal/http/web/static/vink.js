/* vink UI behaviour beyond htmx: copy buttons, two-step destructive
   confirms, switches that post at once, the CSRF header, three keyboard
   shortcuts and the favicon swap while something is down. No framework,
   no build step. */
(function () {
  'use strict';

  // Copies text and says so on the button. The clipboard API exists only
  // over HTTPS and on localhost; elsewhere the browser's own copy command
  // does it, and when that is refused the text stays selected for the keys.
  function copy(b) {
    var t = b.getAttribute('data-copy'), label = b.__label = b.__label || b.textContent;
    var say = function (s, ms) { b.textContent = s; clearTimeout(b.__timer); b.__timer = setTimeout(function () { b.textContent = label; }, ms); };
    var byHand = function () {
      var a = document.createElement('textarea');
      a.className = 'vk-sr'; a.readOnly = true; a.value = t; a.setAttribute('aria-label', 'Text to copy');
      b.after(a); a.focus({ preventScroll: true }); a.select();
      var ok = false;
      try { ok = document.execCommand('copy'); } catch (e) { /* refused */ }
      if (ok) { a.remove(); b.focus({ preventScroll: true }); say('Copied', 1400); return; }
      a.addEventListener('blur', function () { a.remove(); });
      say(/Mac|iPhone|iPad/.test(navigator.platform) ? 'Press Cmd+C' : 'Press Ctrl+C', 6000);
    };
    if (navigator.clipboard) navigator.clipboard.writeText(t).then(function () { say('Copied', 1400); }, byHand); else byHand();
  }

  function wire(root) {
    root = root || document;
    root.querySelectorAll('[data-copy]').forEach(function (b) {
      if (b.__vk) return; b.__vk = 1;
      b.addEventListener('click', function () { copy(b); });
    });
    root.querySelectorAll('.vk-switch').forEach(function (s) {
      if (s.__vk) return; s.__vk = 1;
      s.addEventListener('click', function () {
        if (s.hasAttribute('hx-post')) return; // htmx posts and swaps the row
        var on = s.getAttribute('aria-checked') !== 'true';
        s.setAttribute('aria-checked', on); s.querySelector('.vk-switch__word').textContent = on ? 'on' : 'off';
      });
    });
    root.querySelectorAll('[data-confirm]').forEach(function (b) {
      if (b.__vk) return; b.__vk = 1; var label = b.textContent, timer, at;
      b.addEventListener('click', function (e) {
        if (!b.hasAttribute('data-armed')) {
          e.preventDefault(); e.stopImmediatePropagation();
          b.setAttribute('data-armed', ''); b.textContent = b.getAttribute('data-confirm');
          at = Date.now();
          timer = setTimeout(function () { b.removeAttribute('data-armed'); b.textContent = label; }, 4000);
        } else if (Date.now() - at < 500) { // the second half of a double-click
          e.preventDefault(); e.stopImmediatePropagation();
        } else { clearTimeout(timer); }
      }, true);
    });
  }

  function favicon() {
    var link = document.querySelector('link[rel="icon"]');
    var down = document.querySelector('[data-down-count]');
    if (!link || !down) return;
    var n = parseInt(down.getAttribute('data-down-count'), 10) || 0;
    var want = n > 0 ? link.getAttribute('data-icon-down') : link.getAttribute('data-icon-up');
    if (want && link.getAttribute('href') !== want) link.setAttribute('href', want);
  }

  // The switcher's filter narrows the projects as you type; the start of an
  // org's name keeps all of its projects. Enter opens the first one left.
  function menuFilters(root) {
    root.querySelectorAll('.vk-menu__filter').forEach(function (f) {
      if (f.__vk) return;
      f.__vk = 1;
      var menu = f.parentNode, pop = menu.parentNode;
      var run = function () {
        var q = f.value.trim().toLowerCase(), first = true;
        menu.querySelectorAll('.vk-menu__group').forEach(function (g) {
          var label = g.querySelector('.vk-menu__label > span');
          var inLabel = label && label.textContent.toLowerCase().indexOf(q) === 0, any = false;
          g.querySelectorAll('.vk-menu__item').forEach(function (it) {
            var ok = !q || inLabel || it.firstChild.textContent.toLowerCase().indexOf(q) >= 0;
            it.hidden = !ok;
            if (ok) any = true;
          });
          g.hidden = !!q && (!label || !(any || inLabel));
          var sep = g.previousElementSibling;
          if (sep && sep.tagName === 'HR') sep.hidden = g.hidden || first;
          if (!g.hidden) first = false;
        });
      };
      f.addEventListener('input', run);
      f.addEventListener('keydown', function (e) {
        if (e.key !== 'Enter') return;
        e.preventDefault();
        var first = menu.querySelector('.vk-menu__group:not([hidden]) .vk-menu__item:not([hidden])');
        if (first) first.click();
      });
      pop.addEventListener('toggle', function () {
        f.value = '';
        run();
        if (pop.open && window.matchMedia('(hover: hover)').matches) f.focus();
      });
    });
  }

  // Select mode's "All" box ticks every row of its form.
  function pickAll(root) {
    root.querySelectorAll('[data-pick-all]').forEach(function (a) {
      if (a.__vk) return;
      a.__vk = 1;
      a.addEventListener('change', function () {
        (a.form || document).querySelectorAll('.vk-pick__box').forEach(function (b) { b.checked = a.checked; });
      });
    });
  }

  // The switcher and the user menu are <details> popovers: one open at a
  // time, closed on Escape and on a click outside.
  function popovers(root) {
    root.querySelectorAll('details.vk-popover').forEach(function (d) {
      if (d.__vk) return;
      d.__vk = 1;
      d.addEventListener('toggle', function () {
        if (!d.open) return;
        document.querySelectorAll('details.vk-popover[open]').forEach(function (o) { if (o !== d) o.open = false; });
      });
    });
    if (document.__vkPop) return;
    document.__vkPop = 1;
    document.addEventListener('click', function (e) {
      document.querySelectorAll('details.vk-popover[open]').forEach(function (d) { if (!d.contains(e.target)) d.open = false; });
    });
    document.addEventListener('keydown', function (e) {
      if (e.key !== 'Escape') return;
      document.querySelectorAll('details.vk-popover[open]').forEach(function (d) { d.open = false; var s = d.querySelector('summary'); if (s) s.focus(); });
    });
  }

  function csrf() {
    var m = document.querySelector('meta[name="csrf-token"]');
    return m ? m.getAttribute('content') : '';
  }

  // shown is the path of the monitor the drawer showed last.
  var shown = '';

  // Beside an open drawer the list drops its tags column (the drawer
  // shows them); with nothing selected the list takes the full width.
  // The server renders the drawer only when a monitor is open; the
  // script keeps an empty, hidden one as the target for row clicks.
  function syncDrawer() {
    var page = document.getElementById('page');
    if (!page) return;
    var drawer = document.getElementById('drawer');
    if (!drawer) {
      drawer = document.createElement('aside');
      drawer.className = 'vk-drawer';
      drawer.id = 'drawer';
      page.appendChild(drawer);
    }
    var empty = !drawer.firstElementChild || !!drawer.querySelector('[data-empty]');
    var wasFull = page.classList.contains('vk-page--full');
    drawer.style.display = empty ? 'none' : '';
    // the row of the open monitor is marked, however it was opened
    var body = drawer.querySelector('#drawer-body[hx-get]'), form = drawer.querySelector('#monitor-form');
    var path = body ? body.getAttribute('hx-get') : form ? form.getAttribute('action').replace(/\/edit$/, '') : '';
    if (path) shown = path;
    document.querySelectorAll('#list a.vk-row').forEach(function (r) {
      if (path && r.getAttribute('href') === path) r.setAttribute('aria-current', 'true'); else r.removeAttribute('aria-current');
    });
    page.classList.toggle('vk-page--full', empty);
    // under 960px the drawer is the page: start it at the top, not where the list was scrolled to
    if (wasFull && !empty && window.matchMedia('(max-width: 960px)').matches) window.scrollTo(0, 0);
  }

  // The monitor form's live preview: htmx 4 listens on an element for its
  // own events only, so a change anywhere in the form becomes a "preview"
  // event on the form's sentinel, which posts the form (debounced there).
  document.addEventListener('change', function (e) {
    var f = e.target && e.target.closest ? e.target.closest('form') : null;
    var s = f && f.querySelector('[data-preview]');
    if (s) s.dispatchEvent(new CustomEvent('preview'));
  });
  document.addEventListener('DOMContentLoaded', function () {
    wire(document); popovers(document); menuFilters(document); pickAll(document); favicon(); syncDrawer();
    focus(invalid(document));
    // the tab strip scrolls sideways on phones: keep the current tab in view
    var tab = document.querySelector('.vk-tab[aria-current]');
    if (tab && tab.scrollIntoView) tab.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  });
  document.addEventListener('htmx:after:settle', function () { wire(document); popovers(document); menuFilters(document); pickAll(document); favicon(); syncDrawer(); });
  // htmx 4 hands the request context as e.detail.ctx (htmx 2 put headers
  // on e.detail). Set the header where it exists, and for a state-changing
  // request without a form put the token in the body too, so a bare
  // hx-post button such as the channel switch passes the CSRF check.
  document.addEventListener('htmx:config:request', function (e) {
    var t = csrf();
    if (!t || !e.detail) return;
    var ctx = e.detail.ctx || e.detail;
    ctx.__at = Date.now();
    var req = ctx.request || ctx;
    var headers = req.headers || ctx.headers;
    if (headers) headers['X-CSRF-Token'] = t;
    var method = String(req.method || 'GET').toUpperCase();
    var body = req.body;
    if (method !== 'GET' && body && typeof body.has === 'function' && !body.has('_csrf')) body.append('_csrf', t);
  });

  // A poll morphs its region into the new markup, so focus, the scroll
  // position and a half-read row survive. Whether a <details> is open is
  // the reader's choice, and an open observation row is left alone: it
  // never changes, and its body was loaded into it.
  htmx.config.morphIgnore.push('open');
  htmx.config.morphSkip += ', .vk-obsrow[open]';

  // A tab in the background polls once a minute, which keeps the favicon
  // honest. htmx could filter this in hx-trigger, but its filters need eval
  // and the Content-Security-Policy forbids that.
  document.addEventListener('every', function (e) {
    var now = Date.now();
    if (document.visibilityState === 'hidden' && now - (e.target.__polled || 0) < 55000) e.stopImmediatePropagation();
    else e.target.__polled = now;
  }, true);

  // One error Notice for a request that failed, above what was being done:
  // the page keeps what it showed, a form keeps what was typed. vink sends
  // the Notice itself; anything else (a proxy's error page, no answer at
  // all) gets one from here. The next request that works takes it away; a
  // poll takes away only a poll's.
  var note = null;
  function notice(title, text) {
    return '<div class="vk-notice vk-notice--error" role="alert"><i class="vk-glyph vk-glyph--down" aria-hidden="true"></i><div class="vk-notice__text"><p><b class="vk-notice__title">' + title + '</b> ' + text + '</p></div></div>';
  }
  function polled(ctx) { return !!ctx.sourceEvent && ctx.sourceEvent.type === 'every'; }
  function say(ctx, from, html) {
    var t = document.createElement('template');
    t.innerHTML = html;
    var n = t.content.firstElementChild, poll = polled(ctx);
    if (note && note.isConnected && poll && note.textContent === n.textContent) return; // said already
    if (note) note.remove();
    note = n;
    note.__poll = poll;
    var box = from.closest('#tab, .vk-drawer') || document.querySelector('main');
    var head = box.matches('main') && box.querySelector('.vk-main__head');
    if (head) head.after(note); else box.prepend(note);
    if (!poll) note.scrollIntoView({ block: 'nearest' });
  }
  document.addEventListener('htmx:after:request', function (e) {
    var ctx = e.detail.ctx, status = ctx.response.status, form = document.getElementById('monitor-form');
    var token = ctx.response.headers.get('X-CSRF-Token');
    if (token) {
      document.querySelector('meta[name="csrf-token"]').setAttribute('content', token);
      document.querySelectorAll('input[name="_csrf"]').forEach(function (i) { i.value = token; });
    }
    if (status >= 400 && status !== 422) {
      e.preventDefault(); // no swap
      var own = ctx.text.indexOf('<div class="vk-notice') === 0;
      say(ctx, ctx.sourceElement, own ? ctx.text : notice('That did not work.', 'The answer was an error ' + status + ' that did not come from vink. Try again.'));
    } else if (ctx.hx.redirect && ctx.request.method === 'GET' && form) {
      // signed out while a monitor is being written: stay, the form would be lost
      e.preventDefault();
      say(ctx, form, notice('You are signed out.', 'Sign in again <a class="vk-link" target="_blank" href="' + ctx.hx.redirect.replace(/&/g, '&amp;').replace(/"/g, '&quot;') + '">in a new tab</a>, then come back and save.'));
    } else if (note && (note.__poll || !polled(ctx))) { note.remove(); note = null; }
  });
  document.addEventListener('htmx:error', function (e) {
    var ctx = e.detail.ctx;
    if (!ctx || ctx.response) return;
    // a request that a newer one replaced is no failure; one that ran into the time limit is
    if (e.detail.error && e.detail.error.name === 'AbortError' && Date.now() - ctx.__at < htmx.config.defaultTimeout) return;
    say(ctx, ctx.sourceElement, notice('vink did not answer.', polled(ctx) ? 'What you see may be out of date.' : 'Check the connection and try again.'));
  });

  // While a request runs, the button that sent it is dimmed and takes no
  // second click. It is not disabled: that would drop the focus.
  document.addEventListener('htmx:before:request', function (e) {
    var ctx = e.detail.ctx;
    if (polled(ctx)) return;
    var b = ctx.request.submitter || ctx.sourceElement;
    if (b.matches('.vk-btn, .vk-switch')) { ctx.__busy = b; b.setAttribute('aria-busy', 'true'); }
    // what had the focus, and the incident it belongs to: see below
    ctx.__from = document.activeElement !== document.body ? document.activeElement : b;
    ctx.__row = ctx.__from.closest('.vk-irow[id]');
    ctx.__inDrawer = !!ctx.__from.closest('#drawer');
  });
  document.addEventListener('htmx:finally:request', function (e) {
    if (e.detail.ctx.__busy) e.detail.ctx.__busy.removeAttribute('aria-busy');
  });
  document.addEventListener('click', function (e) {
    if (e.target.closest && e.target.closest('[aria-busy="true"]')) { e.preventDefault(); e.stopImmediatePropagation(); }
  }, true);

  // Focus follows what a click or a key brought up: the field to correct,
  // the drawer that opened, the row it was opened from, and otherwise the
  // same control again, where the swap replaced it.
  function focus(el, opts) {
    if (!el) return false;
    if (!el.matches('a[href], button, input, select, textarea')) el.setAttribute('tabindex', '-1');
    el.focus(opts);
    return document.activeElement === el;
  }
  function invalid(root) { return root.querySelector('[aria-invalid="true"]'); }
  function ownText(el) { return Array.prototype.filter.call(el.childNodes, function (n) { return n.nodeType === 3; }).map(function (n) { return n.data; }).join(''); }
  function twin(el, root) {
    if (el.id) { var same = document.getElementById(el.id); return same && root.contains(same) ? same : null; }
    var other = { 'pause-form': 'resume-form', 'resume-form': 'pause-form' }[el.getAttribute('form')];
    return Array.prototype.find.call(root.querySelectorAll(el.tagName), function (x) {
      if (other && x.getAttribute('form') === other) return true;
      if (el.matches('.vk-chip')) return x.matches('.vk-chip') && x.name === el.name && ownText(x) === ownText(el);
      if (el.name) return x.name === el.name && x.value === el.value;
      return ['form', 'href', 'hx-post', 'hx-get'].some(function (a) { return el.hasAttribute(a) && x.getAttribute(a) === el.getAttribute(a); });
    }) || null;
  }
  document.addEventListener('htmx:after:swap', function (e) {
    var ctx = e.detail.ctx, from = ctx.__from, drawer = document.getElementById('drawer');
    if (polled(ctx) || !from) return;
    var lost = document.activeElement === document.body || !document.activeElement;
    var t = typeof ctx.target === 'string' ? document.querySelector(ctx.target) : ctx.target;
    if (!t || !t.isConnected) return;
    if (ctx.response && ctx.response.status === 422) { focus(invalid(t)); return; }
    if (t === drawer) {
      if (drawer.querySelector('[data-empty]')) {
        if (!lost) return;
        var row = Array.prototype.find.call(document.querySelectorAll('#list a.vk-row'), function (r) { return r.getAttribute('href') === shown; });
        focus(row || document.querySelector('[data-create]'));
      } else if (ctx.__inDrawer && focus(twin(from, drawer), { preventScroll: true })) {
        return;
      } else if (!drawer.contains(document.activeElement)) {
        focus(drawer.querySelector('.vk-drawer__title'), { preventScroll: true });
      }
      return;
    }
    if (!lost) return;
    var irow = ctx.__row && document.getElementById(ctx.__row.id);
    focus(irow ? irow.querySelector('a') : twin(from, t) || t.querySelector('h1, h2') || document.querySelector('main h1'), { preventScroll: true });
  });

  document.addEventListener('keydown', function (e) {
    var tag = (e.target && e.target.tagName) || '';
    var typing = tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || (e.target && e.target.isContentEditable);
    if (e.key === 'Escape') {
      var close = document.querySelector('[data-drawer-close]');
      if (close) { close.click(); }
      return;
    }
    if (typing || e.metaKey || e.ctrlKey || e.altKey) return;
    if (e.key === '/') { var s = document.querySelector('.vk-top__search'); if (s && s.getClientRects().length) { e.preventDefault(); s.focus(); } }
    if (e.key === 'n') { var c = document.querySelector('[data-create]'); if (c) { e.preventDefault(); c.click(); } }
  });

  window.Vink = { wire: wire, favicon: favicon };
})();
