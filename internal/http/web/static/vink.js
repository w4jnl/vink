/* vink UI behaviour beyond htmx: copy buttons, two-step destructive
   confirms, switches that post at once, the CSRF header, three keyboard
   shortcuts and the favicon swap while something is down. No framework,
   no build step. */
(function () {
  'use strict';

  function wire(root) {
    root = root || document;
    root.querySelectorAll('[data-copy]').forEach(function (b) {
      if (b.__vk) return; b.__vk = 1;
      b.addEventListener('click', function () {
        var t = b.getAttribute('data-copy');
        var done = function () { var l = b.textContent; b.textContent = 'Copied'; setTimeout(function () { b.textContent = l; }, 1400); };
        if (navigator.clipboard) navigator.clipboard.writeText(t).then(done, function () {});
      });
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
      if (b.__vk) return; b.__vk = 1; var label = b.textContent, timer;
      b.addEventListener('click', function (e) {
        if (!b.hasAttribute('data-armed')) {
          e.preventDefault(); e.stopImmediatePropagation();
          b.setAttribute('data-armed', ''); b.textContent = b.getAttribute('data-confirm');
          timer = setTimeout(function () { b.removeAttribute('data-armed'); b.textContent = label; }, 4000);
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
    var req = ctx.request || ctx;
    var headers = req.headers || ctx.headers;
    if (headers) headers['X-CSRF-Token'] = t;
    var method = String(req.method || 'GET').toUpperCase();
    var body = req.body;
    if (method !== 'GET' && body && typeof body.has === 'function' && !body.has('_csrf')) body.append('_csrf', t);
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
