// The notification categories of the desktop app (desktop.md C9): the same names, texts and
// triggers as the board and the phone (push.md 5.5, webui components/notif-cats.js). The app
// shows the hub's alerts itself, so it filters them itself. Pure.

export const CATEGORIES = Object.freeze([
  { id: 'sessions', label: 'Sessions', sub: 'Needs permission, asked a question, failed, summaries', triggers: ['needs_permission', 'asked', 'failed'] },
  { id: 'limits', label: 'Limits', sub: 'Limit at 80% / 95%, window reset', triggers: ['limit_80', 'limit_95', 'reset'] },
  { id: 'switch', label: 'Account switch', sub: 'A session moved, the switch digest', triggers: ['session_moved', 'switch_digest'] },
  { id: 'drain', label: 'Drain', sub: 'Drain started, ended, or pulled early', triggers: ['drain_started', 'drain_ended', 'drain_pulled'] },
  { id: 'usage', label: 'Usage notices', sub: 'Limits changed, usage reset, changed account, weekly drop', triggers: ['limit_change', 'usage_reset', 'seat_change', 'weekly_drop'] },
  { id: 'machines', label: 'Machines', sub: 'A machine went silent with live sessions', triggers: ['machine_silent'] },
]);

export const CATEGORY_IDS = Object.freeze(CATEGORIES.map((c) => c.id));

/** The category of a trigger, or null for one this app does not know (never muted). */
export const categoryOf = (trigger) => CATEGORIES.find((c) => c.triggers.includes(trigger))?.id ?? null;

/** A stored or received mute_categories → the muted ids we know, in display order. */
export const mutedCategories = (list) => CATEGORY_IDS.filter((id) => Array.isArray(list) && list.includes(id));
