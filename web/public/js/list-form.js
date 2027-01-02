// The form for a new list or to change one.
import { state } from './state.js?v=0.11.7';
import { h, field, setFieldError, announce, uid } from './dom.js?v=0.11.7';
import { get, post, put, del, ApiError } from './api.js?v=0.11.7';
import { t, tx, errText, fmtDate } from './i18n.js?v=0.11.7';
import { guardForm, leave, markDirty, saved, page, formError, errBox } from './page.js?v=0.11.7';
import { confirmDialog, optionList, toLocalInput, fromLocalInput } from './forms.js?v=0.11.7';
import { formBar } from './chrome.js?v=0.11.7';
import { loginView } from './login.js?v=0.11.7';
import { groupLabel, isItems, newLabel, joinURL } from './lists.js?v=0.11.7';
import { itemDialog, dateText, answersEditor, pointDialog, dateDialog, pollDialog } from './points.js?v=0.11.7';
import { listSnapshot } from './list-actions.js?v=0.11.7';

export async function editList(id, type, from) {
  if (!state.me) return loginView();
  let list = null;
  if (id) list = await get(`/lists/${id}`);
  const lt = state.site.list_types.find(x => x.id === (list ? list.type : type));
  if (!lt) return page(t('notfound.title'), h('p', {}, t('notfound.text')));
  // a new list from a copy or a template: the form starts filled; nothing is saved before "Save"
  let src = list, srcNote = null;
  if (!id && from) {
    const snap = from.copy ? await listSnapshot(from.copy, true) : (await get(`/templates/${from.template}`)).data;
    if (snap?.type !== lt.id) return page(t('notfound.title'), h('p', {}, t('notfound.text')));
    src = snap;
    srcNote = h('p', { class: 'notice' }, from.copy ? t('copy.notice') : t('template.notice'));
  }
  const groups = await get('/groups');
  const title = h('input', { type: 'text', maxlength: '200', value: from?.copy ? t('copy.title', { title: src.title }) : src?.title || '' });
  const desc = h('textarea', { rows: '4', maxlength: '5000' }, src?.description || '');
  const err = errBox();

  // columns
  // date finding: the columns are optional extra questions, answered once per person
  const extraQ = lt.model === 'dates';
  const ck = (k) => (extraQ ? 'xq.' : 'col.') + k;
  const cols = src?.columns?.length ? structuredClone(src.columns) : extraQ ? [] : [{ id: '', label: t('col.default_name'), type: 'text', required: true }];
  const colBox = h('div', { class: 'columns' });
  // removed columns keep their values and can come back
  const removed = structuredClone(list?.removed_columns || []);
  const removedBox = h('div', {});
  const drawRemoved = () => {
    removedBox.replaceChildren(...(removed.length ? [h('h3', {}, t('col.removed_title')), h('p', { class: 'help' }, t('col.removed_help')),
      h('ul', { class: 'plain' }, removed.map((c, i) => h('li', {}, `${c.label} (${t('col.type.' + c.type)}) `,
        h('button', { type: 'button', class: 'btn small', onclick: () => {
          cols.push(removed.splice(i, 1)[0]); drawRemoved(); drawCols(cols.length - 1); announce(t('col.restored', { name: c.label }));
        } }, t('col.restore'), h('span', { class: 'sr-only' }, ` (${c.label})`)))))] : []));
  };
  const types = ['text', 'number', 'duration', 'email', 'date', 'checkbox', 'select'];
  const drawCols = (focusIdx) => {
    colBox.replaceChildren(...cols.map((c, i) => {
      const lab = h('input', { type: 'text', maxlength: '100', value: c.label, oninput: () => { c.label = lab.value; } });
      const typ = h('select', { onchange: () => { c.type = typ.value; drawCols(i); } }, types.map(x => h('option', { value: x, selected: x === c.type }, t('col.type.' + x))));
      const req = h('input', { type: 'checkbox', checked: c.required, onchange: () => { c.required = req.checked; } });
      const opts = c.type === 'select' ? optionList({
        title: t('col.options'), level: 'h3', keys: 'choice', min: 0, max: 50, items: c.options || [],
        nameOf: (o) => o, text: (o) => o, onChange: (items) => { c.options = [...items]; },
        form: (o) => {
          const inp = h('input', { type: 'text', maxlength: '100', value: o || '' });
          return { nodes: [field(t('choice.label'), inp, { required: true })], read: (others) => {
            const v = inp.value.trim();
            setFieldError(inp, !v ? t('choice.empty') : others.includes(v) ? t('choice.twice') : '');
            if (!v || others.includes(v)) { inp.focus(); return null; }
            return v;
          } };
        } }).box : null;
      const multi = c.type === 'select' ? h('input', { type: 'checkbox', checked: !!c.multiple, onchange: () => { c.multiple = multi.checked; } }) : null;
      const n = i + 1;
      return h('fieldset', { class: 'card column' }, h('legend', {}, t(ck('legend'), { n })),
        field(t('col.label'), lab, { required: true }), field(t('col.type'), typ), field(t('col.required'), req),
        multi ? field(t('col.multiple'), multi, { help: t('col.multiple_help') }) : null, opts,
        h('div', { class: 'actions' },
          h('button', { type: 'button', class: 'btn small', disabled: i === 0, onclick: () => { [cols[i - 1], cols[i]] = [cols[i], cols[i - 1]]; drawCols(i - 1); announce(t('col.moved', { n: i })); } }, t('col.up'), h('span', { class: 'sr-only' }, ` (${t(ck('legend'), { n })})`)),
          h('button', { type: 'button', class: 'btn small', disabled: i === cols.length - 1, onclick: () => { [cols[i + 1], cols[i]] = [cols[i], cols[i + 1]]; drawCols(i + 1); announce(t('col.moved', { n: i + 2 })); } }, t('col.down'), h('span', { class: 'sr-only' }, ` (${t(ck('legend'), { n })})`)),
          h('button', { type: 'button', class: 'btn small danger', disabled: cols.length === 1 && !extraQ, onclick: () => {
            const [gone] = cols.splice(i, 1); if (gone.id) { removed.push(gone); drawRemoved(); }
            drawCols(Math.min(i, cols.length - 1)); if (!cols.length) addCol.focus(); announce(t('col.removed'));
          } }, t('col.remove'), h('span', { class: 'sr-only' }, ` (${t(ck('legend'), { n })})`))));
    }));
    if (focusIdx !== undefined) { markDirty(); colBox.querySelectorAll('fieldset')[focusIdx]?.querySelector('input')?.focus(); }
  };
  drawCols();
  drawRemoved();
  const addCol = h('button', { type: 'button', class: 'btn', onclick: () => { cols.push({ id: '', label: '', type: 'text', required: false }); drawCols(cols.length - 1); } }, t(ck('add')));

  // type settings from the manifest
  const settingInputs = (lt.settings || []).map(s => {
    let v = src ? src.settings?.[s.key] : s.default;
    if (s.key === 'default_view' && list && v === undefined) v = list.settings.table_view ? 'table' : s.default; // lists from before default_view
    if (v === undefined) v = s.default; // a setting newer than the list
    const el = s.type === 'boolean' ? h('input', { type: 'checkbox', checked: !!v })
      : s.type === 'text' ? h('textarea', { maxlength: String(s.max), rows: '3' }, v || '')
      : s.type === 'choice' ? h('select', {}, s.options.map(o => h('option', { value: o.value, selected: v === o.value }, tx(o.label))))
        : h('input', { type: 'number', min: String(s.min), max: String(s.max), step: '1', inputmode: 'numeric', value: String(v) });
    el.dataset.key = s.key; el.dataset.type = s.type;
    return field(tx(s.label), el, { help: s.help ? tx(s.help) : undefined });
  });

  // visibility
  const visName = uid('vis');
  const vis = ['public', 'authenticated', 'groups'].map(v => h('input', { type: 'radio', name: visName, value: v, checked: (src?.visibility || 'authenticated') === v }));
  const groupFilter = h('input', { type: 'search', autocomplete: 'off' });
  const groupBoxes = groups.map(g => h('input', { type: 'checkbox', value: String(g.id), checked: src?.group_ids?.includes(g.id) }));
  const groupNotify = h('input', { type: 'checkbox', checked: true });
  const groupFs = h('fieldset', { class: 'card' }, h('legend', {}, t('vis.groups_choose')),
    groups.length ? [field(t('filter.groups'), groupFilter), h('div', { class: 'checklist' }, groups.map((g, i) => field(groupLabel(g), groupBoxes[i])))] : h('p', { class: 'muted' }, t('vis.no_groups')));
  groupFilter.addEventListener('input', () => {
    const q = groupFilter.value.trim().toLowerCase();
    groups.forEach((g, i) => { groupBoxes[i].closest('.field').hidden = !g.name.toLowerCase().includes(q); });
  });
  const guests = h('input', { type: 'checkbox', checked: !!src?.allow_guests });
  const pub = h('input', { type: 'checkbox', checked: !!src?.entries_public });
  const closed = h('input', { type: 'checkbox', checked: !!list?.closed });
  // schedule: dates in local time, reminders as number + unit
  const publishAt = h('input', { type: 'datetime-local', value: toLocalInput(src?.publish_at) });
  const closesAt = h('input', { type: 'datetime-local', value: toLocalInput(src?.closes_at) });
  const units = [['minutes', 1], ['hours', 60], ['days', 1440]];
  const remRows = [0, 1, 2].map(i => {
    const m = src?.reminders?.[i];
    const [unit, f] = m ? [...units].reverse().find(([, f]) => m % f === 0) : ['hours', 60];
    const num = h('input', { type: 'number', min: '1', step: '1', inputmode: 'numeric', value: m ? String(m / f) : '' });
    const sel = h('select', {}, units.map(([u, f2]) => h('option', { value: String(f2), selected: u === unit }, t('unit.' + u))));
    return { num, sel, el: h('fieldset', { class: 'inline' }, h('legend', {}, t('schedule.reminder_n', { n: i + 1 })), field(t('schedule.amount'), num), field(t('schedule.unit'), sel)) };
  });
  const remHelp = h('p', { class: 'help', id: uid('help') }, t('schedule.reminders_help'));
  const remFs = h('fieldset', { 'aria-describedby': remHelp.id }, h('legend', {}, t('schedule.reminders')), remHelp, remRows.map(r => r.el));
  const syncVis = () => { const v = vis.find(r => r.checked).value; groupFs.hidden = v !== 'groups'; guests.disabled = v !== 'public'; if (v !== 'public') guests.checked = false; };
  vis.forEach(r => r.addEventListener('change', syncVis));
  syncVis();

  // invitation link: register and take part through the link or QR code (existing lists)
  const inviteBox = h('div', { class: 'card' });
  const drawInvite = (focus) => {
    const parts = [h('h3', {}, t('invite.title')), h('p', { class: 'help' }, t('invite.help'))];
    if (!list) parts.push(h('p', { class: 'muted' }, t('invite.after_save')));
    else if (list.invite) {
      const link = h('input', { type: 'text', readonly: true, value: joinURL(id, list.invite) });
      parts.push(field(t('invite.link'), link),
        h('div', { class: 'actions' },
          h('button', { type: 'button', class: 'btn', onclick: async () => {
            try { await navigator.clipboard.writeText(link.value); announce(t('qr.copied')); } catch { link.select(); announce(t('qr.copy_failed')); }
          } }, t('qr.copy')),
          h('a', { class: 'btn', href: `#/l/${id}/qr` }, t('qr.button')),
          h('button', { type: 'button', class: 'btn', onclick: () => confirmDialog(t('invite.renew_title'), t('invite.renew_text'), t('invite.renew'), async () => {
            list.invite = (await post(`/lists/${id}/invite`)).invite; announce(t('invite.renewed')); drawInvite('input');
          }) }, t('invite.renew')),
          h('button', { type: 'button', class: 'btn danger', onclick: () => confirmDialog(t('invite.off_title'), t('invite.off_text'), t('invite.off'), async () => {
            await del(`/lists/${id}/invite`); list.invite = ''; announce(t('invite.switched_off')); drawInvite('button');
          }) }, t('invite.off'))));
    } else {
      parts.push(h('button', { type: 'button', class: 'btn', onclick: async () => {
        try { list.invite = (await post(`/lists/${id}/invite`)).invite; announce(t('invite.switched_on')); drawInvite('input'); } catch (e) { announce(errText(e)); }
      } }, t('invite.on')));
    }
    inviteBox.replaceChildren(...parts);
    if (focus) inviteBox.querySelector(focus)?.focus();
  };
  drawInvite();

  // date finding, simple survey: answer options (default yes, maybe, no), add and remove
  const ltModel = state.site.list_types.find(x => x.id === lt.id);
  const answersEd = ['dates', 'survey'].includes(ltModel?.model) && !ltModel.item_answers
    ? answersEditor(src?.answers, 'h2', t(ltModel.model === 'dates' ? 'answers.help' : 'survey.answers_help')) : null;
  const answersBox = answersEd?.box || null;
  // less important, optional settings: folded away so the form stays clear
  const more = h('details', { class: 'more-settings' }, h('summary', {}, t('edit.more')), answersBox,
    settingInputs.length ? h('section', {}, h('h2', {}, t('edit.rules')), settingInputs) : null,
    h('section', {}, h('h2', {}, t('edit.more_access')),
      field(t('edit.guests'), guests, { help: t('edit.guests_help') }), field(t('edit.entries_public'), pub, { help: t('edit.entries_public_help') }),
      field(t('edit.closed'), closed), inviteBox),
    h('section', {}, h('h2', {}, t('edit.schedule')),
      field(t('schedule.publish_at'), publishAt, { help: t('schedule.publish_at_help') }), remFs));
  // the points of the list (dates, questions, answers): the same editor when creating and when
  // editing; nothing goes to the server before "Save", "Cancel" drops every change
  let datesBox = null, itemsEd = null;
  const model = state.site.list_types.find(x => x.id === lt.id)?.model;
  if (['dates', 'items', 'survey', 'poll'].includes(model)) {
    const isDates = model === 'dates', isSurvey = model === 'survey', isPoll = model === 'poll';
    const complexQ = isSurvey && !!ltModel?.item_answers;
    const pre = isDates ? 'dates' : isSurvey ? 'survey' : isPoll ? 'poll' : 'items';
    // entries: { id (saved point), it (as saved), body (changed or new, else null) }
    const current = id ? (await get(`/lists/${id}/items`)).items : [];
    const entries = id ? current.map(it => ({ id: it.id, it, body: null }))
      : (src?.items || []).map(b => ({ id: 0, it: null, body: structuredClone(b) })); // from a copy or template
    const gone = []; // saved points to delete with "Save"
    const asItem = (e) => {
      const o = { ...(e.it || {}), ...(e.body || {}) };
      if (Array.isArray(o.assignees)) o.assignees = o.assignees.map(a => (typeof a === 'string' ? { email: a } : a));
      return o;
    };
    const textOf = (e) => {
      const b = asItem(e);
      if (isDates) return dateText(b) + (b.capacity ? ` (${t('dates.places_n', { n: b.capacity })})` : '');
      const name = b.title || (b.kind ? t('q.kind.' + b.kind) : '');
      return name + (b.due_at ? ` (${t('items.due_on', { date: fmtDate(b.due_at) })})` : '') + (b.capacity ? ` (${t('dates.places_n', { n: b.capacity })})` : '');
    };
    const openDialog = (e, done) => {
      const it = e ? asItem(e) : null;
      if (isDates) dateDialog(null, it, null, done);
      else if (isSurvey) pointDialog(null, it, null, done, complexQ, !!ltModel?.pages);
      else if (isPoll) pollDialog(null, it, null, done);
      else itemDialog(null, it, null, done);
    };
    const ul = h('ul', { class: 'pending-dates' });
    const none = h('p', { class: 'muted' }, t(pre + '.empty'));
    const focusRow = (i, ...acts) => { // the first of these buttons the row still has
      const row = ul.children[i];
      ([...acts, 'edit'].map(x => row?.querySelector(`[data-act="${x}"]`)).find(Boolean) || addBtn).focus();
    };
    const addBtn = h('button', { type: 'button', class: 'btn', onclick: () => openDialog(null, (b) => {
      entries.push({ id: 0, it: null, body: b }); draw(); markDirty(); announce(t('dates.added', { date: textOf(entries.at(-1)) })); addBtn.focus();
    }) }, t(isDates ? 'dates.add_new' : complexQ ? 'q.add' : pre + '.add'));
    const draw = () => {
      none.hidden = entries.length > 0;
      ul.replaceChildren(...entries.map((e, i) => {
        const label = textOf(e);
        const btn = (act, text, onclick, cls = 'btn small') => h('button', { type: 'button', class: cls, 'data-act': act, onclick }, text, h('span', { class: 'sr-only' }, ` ${label}`));
        const move = (d) => { [entries[i], entries[i + d]] = [entries[i + d], entries[i]]; draw(); markDirty(); announce(t('items.moved')); focusRow(i + d, d < 0 ? 'up' : 'down', d < 0 ? 'down' : 'up'); };
        return h('li', {}, label, ' ',
          btn('edit', t('edit'), () => openDialog(e, (b) => { e.body = b; draw(); markDirty(); announce(t('dates.changed', { date: textOf(e) })); focusRow(i, 'edit'); })),
          !isDates && i > 0 ? btn('up', t('items.up'), () => move(-1)) : null,
          !isDates && i < entries.length - 1 ? btn('down', t('items.down'), () => move(1)) : null,
          btn('delete', t('delete'), () => {
            const drop = () => { entries.splice(i, 1); if (e.id) gone.push({ id: e.id, label }); draw(); markDirty(); announce(t('dates.removed', { date: label })); focusRow(Math.min(i, entries.length - 1), 'delete'); };
            if (e.id) confirmDialog(t('edit.item_delete_title'), t('edit.item_delete_text', { title: label }), t('delete'), async () => drop());
            else drop();
          }, 'btn small danger'));
      }));
    };
    draw();
    // with "Save": delete, change, add, then the order; done steps are kept, so saving again
    // after an error only repeats what is still open
    const apply = async (lid) => {
      const failed = [];
      for (const x of [...gone]) {
        try { await del(`/lists/${lid}/items/${x.id}`); gone.splice(gone.indexOf(x), 1); } catch (e) {
          if (e instanceof ApiError && e.status === 404) gone.splice(gone.indexOf(x), 1); else failed.push(x.label);
        }
      }
      for (const e of entries) {
        if (!e.body) continue;
        try {
          if (e.id) await put(`/lists/${lid}/items/${e.id}`, e.body);
          else e.id = (await post(`/lists/${lid}/items`, e.body)).id;
          e.it = asItem(e); e.body = null;
        } catch { failed.push(textOf(e)); }
      }
      const ids = entries.filter(e => e.id).map(e => e.id);
      if (id && !isDates && ids.join() !== current.map(it => it.id).join()) {
        try { await put(`/lists/${lid}/items/order`, { ids }); current.splice(0, current.length, ...ids.map(x => ({ id: x }))); } catch { failed.push(t('edit.order')); }
      }
      return failed;
    };
    itemsEd = { apply };
    datesBox = h('section', {}, h('h2', {}, t(pre + '.list')), h('p', { class: 'help' }, t(id ? 'edit.items_help' : pre + '.new_help')), none, ul, addBtn);
  }
  // saving: also from the question when leaving the page with changes (then it goes on to where the person wanted)
  // One save at a time: whoever asks again meanwhile gets the same one, and it goes on until nothing typed is left.
  let running = null, savedId = id; // of a new list: known as soon as it is created
  const save = () => running ||= (async () => {
    for (;;) {
      const { edits } = leave;
      const ok = await store();
      if (!ok) return false;
      if (leave.form === form && leave.edits !== edits) continue;
      announce(ok.said);
      if (leave.form === form) saved(`#/l/${savedId}`);
      return true;
    }
  })().finally(() => { running = null; });
  const store = async () => {
    setFieldError(title, title.value.trim() ? '' : t('err.title'));
    if (!title.value.trim()) { title.focus(); return false; }
    const settings = {};
    for (const el of form.querySelectorAll('[data-key]')) settings[el.dataset.key] = el.dataset.type === 'boolean' ? el.checked : el.dataset.type === 'choice' || el.dataset.type === 'text' ? el.value : Number(el.value);
    const body = { type: lt.id, title: title.value, description: desc.value, columns: cols.map(c => ({ ...c, options: c.type === 'select' ? c.options || [] : undefined, multiple: c.type === 'select' ? !!c.multiple : undefined })),
      settings, visibility: vis.find(r => r.checked).value, group_ids: [...groupBoxes.filter(b => b.checked).map(b => Number(b.value)),
        ...(list?.group_ids || []).filter(id => !groups.some(g => g.id === id))], // private groups of others stay
      allow_guests: guests.checked, entries_public: pub.checked, closed: closed.checked, notify: groupNotify.checked,
      publish_at: fromLocalInput(publishAt.value), closes_at: fromLocalInput(closesAt.value),
      reminders: remRows.filter(r => r.num.value !== '').map(r => Math.round(Number(r.num.value) * Number(r.sel.value))),
      answers: answersEd ? answersEd.collect() : undefined };
    try {
      if (id) {
        await put(`/lists/${id}`, body);
        const failed = itemsEd ? await itemsEd.apply(id) : [];
        if (failed.length) { // the list is saved; what is still open stays in the form
          err.textContent = t('edit.items_not_saved', { items: failed.join('; ') }); err.hidden = false; err.scrollIntoView({ block: 'center' }); return false;
        }
        return { said: t('list.saved') };
      }
      if (savedId) await put(`/lists/${savedId}`, body); else savedId = (await post('/lists', body)).id;
      const failed = itemsEd ? await itemsEd.apply(savedId) : [];
      return { said: failed.length ? t('dates.not_saved', { dates: failed.join('; ') }) : t('list.created') };
    } catch (e) { more.open = true; formError(err, e); err.scrollIntoView({ block: 'center' }); return false; }
  };
  const form = h('form', { novalidate: true, onsubmit: (ev) => { ev.preventDefault(); return save(); } },
  h('section', {}, h('h2', {}, t('edit.basics')), field(t('edit.title'), title, { required: true }), field(t('edit.description'), desc)),
  datesBox,
  isItems(lt.id) && !extraQ ? null : h('section', {}, h('h2', {}, t(extraQ ? 'xq.title' : 'edit.columns')), h('p', { class: 'help' }, t(extraQ ? 'xq.help' : 'edit.columns_help')), colBox, addCol, removedBox),
  h('section', {}, h('h2', {}, t('edit.access')),
    h('fieldset', {}, h('legend', {}, t('vis.legend')), vis.map(r => field(t('vis.' + r.value), r, { help: t('vis.' + r.value + '_help') }))),
    groupFs, field(t('schedule.closes_at'), closesAt, { help: t('schedule.closes_at_help') }),
    field(t('notify.people'), groupNotify, { help: t('notify.list_help') })),
  more,
  err, h('div', { class: 'actions' }, h('button', { class: 'btn primary', type: 'submit' }, t('save')),
    h('a', { class: 'btn', href: id ? `#/l/${id}` : '#/lists' }, t('cancel'))));
  page(id ? t('edit.title_edit', { title: list.title }) : newLabel(lt), srcNote, formBar(form, id ? `#/l/${id}` : '#/lists'), form);
  guardForm(form, save);
}
