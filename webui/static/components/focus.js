// A redraw replaces the sidebar and the page, and with them the element that has the keyboard
// focus. focusMark remembers which one it was, findMarked finds it again in the new page: by
// its data-key, else by what it is (a link's address, its label or its text) and which of
// those alike it was.

const FOCUSABLE = 'a[href], button, input, select, textarea, summary';

const sig = (el) => `${el.tagName}|${el.getAttribute('href') ?? el.getAttribute('aria-label') ?? el.textContent}`;
const alike = (s, root) => [...root.querySelectorAll(FOCUSABLE)].filter((el) => sig(el) === s);

export function focusMark(el, root = document) {
  if (!el || !el.dataset) return null;
  if (el.dataset.key) return { el, key: el.dataset.key };
  if (!el.matches(FOCUSABLE)) return null;
  const s = sig(el);
  return { el, sig: s, n: alike(s, root).indexOf(el) };
}

export function findMarked(mark, root = document) {
  if (mark.key) return root.querySelector(`[data-key="${CSS.escape(mark.key)}"]`);
  return alike(mark.sig, root)[mark.n] || null;
}
