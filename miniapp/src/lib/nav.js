// FE-01: initData is no longer carried in URLs (auth lives in an HttpOnly cookie).
// Kept as no-op wrappers so existing call sites keep working; any legacy `init`
// query parameter is stripped defensively.
export function withInit(path) {
  const value = String(path);
  if (value.indexOf('init=') === -1) return value;
  try {
    const url = new URL(value, 'http://local');
    url.searchParams.delete('init');
    return url.pathname + url.search + url.hash;
  } catch (e) {
    return value;
  }
}

export function navWithInit(goto, path) {
  return goto(withInit(path));
}
