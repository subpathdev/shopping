// The category screen: names per language, rename, add and remove names,
// delete (with the count of affected items first) and merge. It only calls the
// API; the rules are the server's.
const J = { 'Content-Type': 'application/json' };

export const TEXT = {
  de: {
    title: 'Kategorien', language: 'Sprache', add: 'Kategorie anlegen', addName: 'Name hinzufügen', rename: 'Umbenennen', remove: 'Name entfernen',
    del: 'Löschen', merge: 'Zusammenführen', close: 'Schließen', noName: 'kein Name in dieser Sprache', askNew: 'Neuer Name:', askName: 'Name:', askRename: (n) => `${n} umbenennen in:`,
    askMerge: (n) => `${n} zusammenführen mit (Name oder Nummer):`, confirmDelete: (n, o, b) => `${n} löschen? ${o} offene Artikel verlieren die Kategorie, ${b} gekaufte behalten ihren Verlauf ohne Kategorie.`,
    done: 'Erledigt.', failed: 'Das hat nicht geklappt: ', offline: 'Nur mit Netz möglich.',
  },
  en: {
    title: 'Categories', language: 'Language', add: 'Add a category', addName: 'Add a name', rename: 'Rename', remove: 'Remove a name',
    del: 'Delete', merge: 'Merge', close: 'Close', noName: 'no name in this language', askNew: 'New name:', askName: 'Name:', askRename: (n) => `Rename ${n} to:`,
    askMerge: (n) => `Merge ${n} into (name or number):`, confirmDelete: (n, o, b) => `Delete ${n}? ${o} open items lose their category, ${b} bought ones keep their history without one.`,
    done: 'Done.', failed: 'That did not work: ', offline: 'Needs a connection.',
  },
};

// plan decides what a category row offers; pure, so it can be tested.
export function rows(cats, lang) {
  return cats.map((c) => ({
    id: c.id,
    has: c.language === lang,
    names: c.language === lang ? [c.name, ...(c.aliases ?? [])] : [],
    fallback: c.language === lang ? '' : c.name,
  }));
}

async function post(path, body) {
  const res = await fetch(path, { method: 'POST', cache: 'no-store', headers: J, body: JSON.stringify(body) });
  const data = await res.json().catch(() => ({}));
  return { ok: res.ok, data };
}

export function categoryScreen(lang, { onChange }) {
  const t = TEXT[lang];
  const dlg = document.createElement('dialog');
  dlg.id = 'categories';
  document.body.append(dlg);
  let shown = lang;
  const e = (tag, text) => { const n = document.createElement(tag); if (text !== undefined) n.textContent = text; return n; };
  const button = (text, fn) => { const b = e('button', text); b.type = 'button'; b.addEventListener('click', fn); return b; };

  async function run(path, body) {
    let r;
    try { r = await post(path, body); } catch { alert(t.offline); return false; }
    if (!r.ok) { alert(t.failed + (r.data.error ?? '')); return false; }
    onChange();
    await draw();
    return true;
  }

  async function draw() {
    dlg.replaceChildren(e('h2', t.title));
    const pick = document.createElement('input');
    pick.value = shown; pick.size = 5; pick.setAttribute('aria-label', t.language);
    pick.addEventListener('change', () => { shown = pick.value.trim().toLowerCase() || lang; draw(); });
    const lab = e('label', `${t.language} `); lab.append(pick);
    dlg.append(lab);
    let cats = [];
    try {
      const res = await fetch(`/api/v1/categories?language=${encodeURIComponent(shown)}`, { cache: 'no-store' });
      if (!res.ok) throw new Error(String(res.status));
      cats = (await res.json()).categories;
    } catch { dlg.append(e('p', t.offline), button(t.close, () => dlg.close())); return; }
    const ul = e('ul');
    for (const r of rows(cats, shown)) {
      const li = e('li');
      const label = r.has ? r.names.join(', ') : `${r.fallback} (${t.noName})`;
      li.append(e('strong', `#${r.id} `), e('span', `${label} `));
      for (const n of r.names) {
        li.append(button(`✎ ${n}`, async () => {
          const to = prompt(t.askRename(n), n);
          if (to && to !== n) await run('/api/v1/categories/rename', { category: String(r.id), language: shown, from: n, to });
        }), button(`× ${n}`, () => run('/api/v1/categories/remove-name', { category: String(r.id), name: n })));
      }
      li.append(button(`+ ${t.addName}`, async () => {
        const n = prompt(t.askName);
        if (n) await run('/api/v1/categories/save', { category: String(r.id), names: { [shown]: [n] } });
      }));
      li.append(button(t.merge, async () => {
        const into = prompt(t.askMerge(r.names[0] ?? r.fallback));
        if (into) await run('/api/v1/categories/merge', { from: String(r.id), into });
      }));
      li.append(button(t.del, async () => {
        const pre = await post('/api/v1/categories/delete', { category: String(r.id) });
        if (!pre.ok) { alert(t.failed + (pre.data.error ?? '')); return; }
        if (confirm(t.confirmDelete(r.names[0] ?? r.fallback, pre.data.open, pre.data.bought))) {
          await run('/api/v1/categories/delete', { category: String(r.id), confirm: true });
        }
      }));
      ul.append(li);
    }
    dlg.append(ul);
    dlg.append(button(t.add, async () => {
      const n = prompt(t.askNew);
      if (n) await run('/api/v1/categories/save', { names: { [shown]: [n] } });
    }), button(t.close, () => dlg.close()));
  }

  return { open() { dlg.showModal(); return draw(); } };
}
