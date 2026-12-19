// The account screen: who you are, the household's members, invite links and
// the language. It talks to /api/v1/me, /members and /invites; the list itself
// stays in app.js.
const J = { 'Content-Type': 'application/json' };

export const TEXT = {
  de: {
    categories: 'Kategorien verwalten', account: 'Konto', signIn: 'Anmelden', signOut: 'Abmelden', signInFirst: 'Bitte anmelden.', noHousehold: 'Du bist noch in keinem Haushalt. Öffne einen Einladungslink.',
    members: 'Mitglieder', you: 'du', owner: 'Besitzer', remove: 'Entfernen', confirmRemove: (n) => `${n} entfernen? Die privaten Artikel dieser Person werden gelöscht.`,
    invites: 'Einladungen', invite: 'Mitglied einladen', inviteHousehold: 'Neuen Haushalt einladen', revoke: 'Zurückziehen', expires: 'gültig bis', copy: 'Link kopieren',
    link: 'Einladungslink (wird nur jetzt angezeigt)', language: 'Sprache', household: 'Haushalt', deleteHousehold: 'Haushalt löschen',
    confirmDelete: 'Den ganzen Haushalt mit allen Artikeln und Mitgliedern löschen? Das geht nicht rückgängig.', close: 'Schließen', joined: 'Willkommen im Haushalt.', badInvite: 'Der Einladungslink gilt nicht (mehr).', failed: 'Das hat nicht geklappt.',
  },
  en: {
    categories: 'Manage categories', account: 'Account', signIn: 'Sign in', signOut: 'Sign out', signInFirst: 'Please sign in.', noHousehold: 'You are not in a household yet. Open an invite link.',
    members: 'Members', you: 'you', owner: 'owner', remove: 'Remove', confirmRemove: (n) => `Remove ${n}? Their private items are deleted.`,
    invites: 'Invites', invite: 'Invite a member', inviteHousehold: 'Invite to a new household', revoke: 'Revoke', expires: 'valid until', copy: 'Copy link',
    link: 'Invite link (shown only now)', language: 'Language', household: 'Household', deleteHousehold: 'Delete household',
    confirmDelete: 'Delete the whole household with all items and members? This cannot be undone.', close: 'Close', joined: 'Welcome to the household.', badInvite: 'The invite link is not valid (any more).', failed: 'That did not work.',
  },
};

export function loginURL(returnTo) {
  return `/auth/login?return_to=${encodeURIComponent(returnTo)}`;
}

// inviteCode returns the code of /invite/<code>, or '' for any other path.
export function inviteCode(path) {
  const m = /^\/invite\/([A-Za-z0-9_-]{20,})\/?$/.exec(path);
  return m ? m[1] : '';
}

async function call(method, path, body) {
  const res = await fetch(path, { method, cache: 'no-store', headers: body ? J : {}, body: body ? JSON.stringify(body) : undefined });
  const data = res.status === 204 ? null : await res.json().catch(() => null);
  return { status: res.status, ok: res.ok, data };
}

// signOut ends the session on the server. Only a confirmed sign-out counts: if
// the server did not say so, the person must not be told they are signed out.
// When the identity provider is to end its session too, the server answers
// with the address to go to next.
export async function signOut(doCall = call) {
  try {
    const r = await doCall('POST', '/auth/logout', {});
    if (r.status === 204) return { ok: true, next: '' };
    if (r.status === 200 && r.data && typeof r.data.redirect === 'string' && r.data.redirect.startsWith('http')) return { ok: true, next: r.data.redirect };
    return { ok: false, next: '' };
  } catch {
    return { ok: false, next: '' };
  }
}

// redeem joins the household of an invite link; the result says what to tell the person.
export async function redeem(code, lang) {
  const t = TEXT[lang];
  const r = await call('POST', '/api/v1/invites/redeem', { code });
  if (r.status === 401) return { signIn: true };
  return { message: r.ok ? t.joined : t.badInvite, ok: r.ok };
}

export function accountScreen(lang, { onLanguage, onGone, onCategories }) {
  const t = TEXT[lang];
  const dlg = document.createElement('dialog');
  dlg.id = 'account';
  document.body.append(dlg);
  const e = (tag, text, cls) => { const n = document.createElement(tag); if (text !== undefined) n.textContent = text; if (cls) n.className = cls; return n; };
  const button = (text, fn) => { const b = e('button', text); b.type = 'button'; b.addEventListener('click', fn); return b; };

  async function draw(fresh) {
    dlg.replaceChildren();
    const me = await call('GET', '/api/v1/me');
    if (me.status === 401) { dlg.append(e('p', t.signInFirst), button(t.signIn, () => { location.href = loginURL(location.pathname); })); return; }
    const who = e('h2', me.data.name);
    dlg.append(who, button(t.signOut, async () => {
      const r = await signOut();
      if (!r.ok) { alert(t.failed); return; }
      onGone('signout');
      dlg.close();
      if (r.next) location.href = r.next;
    }));
    if (!me.data.member) { dlg.append(e('p', t.noHousehold)); dlg.append(button(t.close, () => dlg.close())); return; }
    const owner = me.data.role === 'owner';

    const lng = document.createElement('select');
    for (const l of ['de', 'en']) lng.append(Object.assign(e('option', l), { value: l, selected: l === (me.data.language || lang) }));
    lng.addEventListener('change', async () => { await call('PATCH', '/api/v1/me', { language: lng.value }); onLanguage(lng.value); });
    const lab = e('label', t.language + ' '); lab.append(lng);
    dlg.append(lab);

    dlg.append(button(t.categories, () => { dlg.close(); onCategories(); }));
    const ms = await call('GET', '/api/v1/members');
    dlg.append(e('h3', t.members));
    const ul = e('ul');
    for (const m of ms.data?.members ?? []) {
      const li = e('li', `${m.name}${m.you ? ` (${t.you})` : ''}${m.role === 'owner' ? ` · ${t.owner}` : ''} `);
      if (owner && !m.you) {
        li.append(button(t.remove, async () => {
          if (!confirm(t.confirmRemove(m.name))) return;
          await call('DELETE', `/api/v1/members/${m.id}`);
          draw();
        }));
      }
      ul.append(li);
    }
    dlg.append(ul);

    dlg.append(e('h3', t.invites));
    if (fresh) {
      const url = `${location.origin}/invite/${fresh.code}`;
      const box = e('p'); box.append(e('span', `${t.link}: `), Object.assign(e('input'), { value: url, readOnly: true }),
        button(t.copy, () => navigator.clipboard?.writeText(url)));
      dlg.append(box);
    }
    const inv = await call('GET', '/api/v1/invites');
    const il = e('ul');
    for (const i of inv.data?.invites ?? []) {
      const li = e('li', `${i.kind} · ${t.expires} ${new Date(i.expires_at).toLocaleDateString(lang)} `);
      li.append(button(t.revoke, async () => { await call('DELETE', `/api/v1/invites/${i.id}`); draw(); }));
      il.append(li);
    }
    dlg.append(il);
    const make = (kind) => async () => {
      const r = await call('POST', '/api/v1/invites', { kind });
      if (r.ok) draw(r.data); else alert(t.failed);
    };
    dlg.append(button(t.invite, make('join')));
    if (owner) {
      dlg.append(button(t.inviteHousehold, make('household')));
      dlg.append(button(t.deleteHousehold, async () => {
        if (!confirm(t.confirmDelete)) return;
        const r = await call('DELETE', '/api/v1/household');
        if (r.ok) { onGone('deleted'); dlg.close(); } else alert(t.failed);
      }));
    }
    dlg.append(button(t.close, () => dlg.close()));
  }

  return { open() { dlg.showModal(); return draw(); } };
}
