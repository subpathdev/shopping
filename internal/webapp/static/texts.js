// The texts of the list screen, German and English. A test keeps both languages
// in step (texts.test.js).
export const TEXT = {
  de: {
    title: 'Einkauf', all: 'Alle', none: 'Ohne', today: 'Heute', tomorrow: 'Morgen', date: 'Datum', until: 'bis',
    nothing: 'Nichts zu kaufen.', nothingHere: 'Hier ist nichts zu kaufen.', noList: 'Noch keine Liste. Einmal mit Netz öffnen.',
    later: (n) => `${n} weitere für später`, showAll: 'Alle zeigen', bought: (n) => `Gekauft (${n})`, clear: 'Erledigte entfernen',
    noCategory: 'Keine Kategorie', toSync: (n) => `${n} offen`, notSynced: 'Nicht synchron', synced: 'Synchron', syncNow: 'Jetzt synchronisieren',
    boughtOne: (n) => `${n} gekauft`, removedOne: (n) => `${n} entfernt`, undo: 'Rückgängig',
    dropped: (e) => `Änderung vom Server abgelehnt: ${e}`, refused: (n) => (n > 1 ? `${n} Änderungen abgelehnt.` : 'Eine Änderung abgelehnt.'),
    unknownCat: (c) => `Unbekannte Kategorie: ${c}. Der Artikel hat keine.`, back: (n) => `Zurück auf die Liste: ${n}`, remove: (n) => `Entfernen: ${n}`, tick: (n) => `Gekauft: ${n}`,
    signIn: 'Anmelden', noHousehold: 'Du bist in keinem Haushalt. Öffne einen Einladungslink.', account: 'Konto',
    signInTitle: 'Bitte anmelden', signInText: 'Melde dich an, um die Liste zu sehen.',
    private: 'Nur für mich', privateMark: 'Nur für dich sichtbar', enterName: 'Name eingeben.', nameLong: 'Der Name ist zu lang.', qtyLong: 'Die Menge ist zu lang.', badDate: 'Das Datum muss JJJJ-MM-TT sein.',
  },
  en: {
    title: 'Shopping', all: 'All', none: 'None', today: 'Today', tomorrow: 'Tomorrow', date: 'Date', until: 'until',
    nothing: 'Nothing to buy.', nothingHere: 'Nothing to buy here.', noList: 'No list yet. Open once with signal.',
    later: (n) => `${n} more for later`, showAll: 'Show all', bought: (n) => `Bought (${n})`, clear: 'Clear bought',
    noCategory: 'No category', toSync: (n) => `${n} to sync`, notSynced: 'Not synced', synced: 'Synced', syncNow: 'Tap to sync now',
    boughtOne: (n) => `${n} bought`, removedOne: (n) => `${n} removed`, undo: 'Undo',
    dropped: (e) => `Dropped a change the server refused: ${e}`, refused: (n) => `${n} change${n > 1 ? 's were' : ' was'} refused by the server.`,
    unknownCat: (c) => `Unknown category: ${c}. The item has none.`, back: (n) => `Put back on the list: ${n}`, remove: (n) => `Remove ${n}`, tick: (n) => `Bought: ${n}`,
    signIn: 'Sign in', noHousehold: 'You are in no household. Open an invite link.', account: 'Account',
    signInTitle: 'Please sign in', signInText: 'Sign in to see the list.',
    private: 'Only for me', privateMark: 'Only you can see this', enterName: 'Enter a name.', nameLong: 'The name is too long.', qtyLong: 'The quantity is too long.', badDate: 'The date must be YYYY-MM-DD.',
  },
};
