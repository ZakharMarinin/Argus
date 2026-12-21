// Minimal history router: the app has seven routes and a handful of query params.

export const nav = $state({
  path: typeof location !== 'undefined' ? location.pathname : '/',
  search: typeof location !== 'undefined' ? location.search : '',
});

export type Route =
  | { name: 'overview' }
  | { name: 'containers' }
  | { name: 'container'; nameParam: string }
  | { name: 'uptime'; target: string | null }
  | { name: 'alerts' }
  | { name: 'history' }
  | { name: 'settings' }
  | { name: 'notfound' };

export function parseRoute(path: string, search: string): Route {
  const p = path.replace(/\/+$/, '') || '/';
  if (p === '/') return { name: 'overview' };
  if (p === '/containers') return { name: 'containers' };
  let m = p.match(/^\/containers\/([^/]+)$/);
  if (m) return { name: 'container', nameParam: decodeURIComponent(m[1]!) };
  if (p === '/uptime') {
    const params = new URLSearchParams(search);
    return { name: 'uptime', target: params.get('target') };
  }
  m = p.match(/^\/uptime\/([^/]+)$/);
  if (m) return { name: 'uptime', target: decodeURIComponent(m[1]!) };
  m = p.match(/^\/history(?:\/([^/]+))?$/);
  if (m) return { name: 'history' };
  if (p === '/alerts') return { name: 'alerts' };
  if (p === '/settings') return { name: 'settings' };
  return { name: 'notfound' };
}

export function route(): Route {
  return parseRoute(nav.path, nav.search);
}

function sync(): void {
  if (typeof location === 'undefined') return;
  nav.path = location.pathname;
  nav.search = location.search;
}

export function navigate(to: string, opts: { replace?: boolean } = {}): void {
  if (typeof history === 'undefined') return;
  const current = nav.path + nav.search;
  if (to === current) return;
  const path = to.split(/[?#]/, 1)[0] || '/';
  const pathChanged = path !== nav.path;
  if (opts.replace) history.replaceState(null, '', to);
  else history.pushState(null, '', to);
  sync();
  if (pathChanged && typeof window !== 'undefined') window.scrollTo({ top: 0 });
}

export function href(path: string, query?: Record<string, string | number | null | undefined>): string {
  if (!query) return path;
  const params = new URLSearchParams();
  for (const [k, v] of Object.entries(query)) {
    if (v != null && v !== '') params.set(k, String(v));
  }
  const qs = params.toString();
  return qs ? `${path}?${qs}` : path;
}

export function queryParam(name: string, fallback = ''): string {
  const params = new URLSearchParams(nav.search);
  return params.get(name) ?? fallback;
}

export function setQuery(updates: Record<string, string | number | null | undefined>, path = nav.path): void {
  const params = new URLSearchParams(nav.search);
  for (const [k, v] of Object.entries(updates)) {
    if (v == null || v === '') params.delete(k);
    else params.set(k, String(v));
  }
  const qs = params.toString();
  navigate(qs ? `${path}?${qs}` : path, { replace: true });
}

export function initRouter(): void {
  if (typeof window === 'undefined') return;
  sync();
  window.addEventListener('popstate', sync);
  document.addEventListener('click', (event) => {
    if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
      return;
    }
    const target = event.target as Element | null;
    const anchor = target?.closest?.('a[data-link]') as HTMLAnchorElement | null;
    if (!anchor) return;
    const raw = anchor.getAttribute('href');
    if (!raw || raw.startsWith('http') || raw.startsWith('//') || raw.startsWith('#') || anchor.target === '_blank') return;
    if (anchor.hasAttribute('download')) return;
    event.preventDefault();
    navigate(raw);
  });
}
