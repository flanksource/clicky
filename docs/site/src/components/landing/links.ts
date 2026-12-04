import { DOC, type DocKey } from './content';

// The site is served under a base path (/clicky on GitHub Pages, / on a custom
// domain); Astro does not rewrite hand-written hrefs, so every internal link
// goes through sitePath.
const base = import.meta.env.BASE_URL.replace(/\/+$/, '');

export function sitePath(path: string): string {
  if (!path.startsWith('/')) throw new Error(`sitePath expects a root-relative path, got "${path}"`);
  return `${base}${path}`;
}

export function docHref(key: DocKey): string {
  return sitePath(`/${DOC[key]}/`);
}

// Fails the build when a DOC entry names a page the docs collection does not
// have, so a renamed or deleted page cannot leave a dead link on the landing page.
export function assertDocsExist(ids: Iterable<string>): void {
  const known = new Set(ids);
  const missing = Object.entries(DOC).filter(([, id]) => !known.has(id));
  if (missing.length > 0) {
    const list = missing.map(([key, id]) => `${key} -> ${id}`).join(', ');
    throw new Error(`landing page links to docs pages that do not exist: ${list}. Known ids: ${[...known].sort().join(', ')}`);
  }
}
