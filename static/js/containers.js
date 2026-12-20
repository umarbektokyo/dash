// the containers view: the list, and the panels for the selected one

import { $, el, icon } from './dom.js';
import { ago, pct, size } from './format.js';
import { api } from './api.js';
import { app, current, go, reload, remember, up } from './store.js';
import { graph, meter, panel, props, siteLink, timeline } from './widgets.js';

// look is the colour a container gets: being unhealthy or starting wins over its state
export const look = (c) => (c.health === 'unhealthy' || c.health === 'starting' ? c.health : c.state);

// uptime is how long it has been running, or how long ago it stopped
const uptime = (c) => (up(c) ? (c.since ? ago(c.since) : '—') : c.exited ? ago(c.exited) + ' ago' : '—');

// links only ever point at web pages
const links = (c) => (c.urls || []).filter((u) => /^https?:\/\//.test(u));

// groups puts the containers that match the filter under their compose
// project, with the ones outside any project last
export function groups() {
	const q = $('filter').value.trim().toLowerCase();
	const byProject = new Map();
	for (const c of app.state.containers) {
		if (q && ![c.name, c.image, c.service, c.project].some((s) => s?.toLowerCase().includes(q))) continue;
		const p = c.project || '';
		byProject.set(p, [...(byProject.get(p) || []), c]);
	}
	return [...byProject].sort(([a], [b]) => (a === '') - (b === '') || a.localeCompare(b));
}

// visible is what the arrow keys move through: the shown order, without folded projects
export function visible() {
	return groups().flatMap(([project, list]) => (app.collapsed.has(project) ? [] : list));
}

// renderList shows the containers as a list, or as a grid of boxes
export function renderList() {
	const grid = app.layout === 'grid';
	$('list-header').hidden = $('list').hidden = grid;
	$('boxes').hidden = !grid;
	const target = grid ? $('boxes') : $('list');
	(grid ? $('list') : $('boxes')).replaceChildren(); // the hidden one keeps nothing stale

	const { containers, error } = app.state;
	const all = groups();
	if (!all.length) {
		const why = error || (!app.state.host.captured ? 'Loading…' : containers.length ? 'Nothing matches the filter' : 'No containers');
		target.replaceChildren(el(grid ? 'div' : 'li', { class: 'empty' + (error ? ' error' : '') }, icon('box', 28), why));
		return;
	}
	target.replaceChildren(
		...all.flatMap(([project, list]) => {
			const header = group(project, list, grid ? 'div' : 'li');
			if (app.collapsed.has(project)) return [header];
			return grid ? [header, el('div', { class: 'box-grid' }, list.map(box))] : [header, ...list.map(row)];
		})
	);
}

// group is a compose project's header, which folds it away like a folder
function group(project, list, tag) {
	const toggle = () => {
		app.collapsed[app.collapsed.has(project) ? 'delete' : 'add'](project);
		remember('collapsed', [...app.collapsed]);
		renderList();
	};
	return el(tag, { class: 'group' + (app.collapsed.has(project) ? ' closed' : ''), onclick: toggle },
		icon('chevron', 10, 'disc'),
		icon('folder', 13, 'folder'),
		el('span', { textContent: project || 'not in a compose project' }),
		el('span', { class: 'count', textContent: `${list.filter(up).length} / ${list.length} running` })
	);
}

function row(c, i) {
	const [site] = links(c);
	return el('li', { class: 'cols row' + (i % 2 ? ' even' : '') + (c.name === app.selected ? ' selected' : ''), onclick: () => go(c.name) },
		el('span', { class: 'icon ' + look(c) }, icon('box', 13)),
		el('span', { class: 'name' },
			el('span', { textContent: c.name }),
			c.service && c.service !== c.name ? el('small', { textContent: c.service }) : null,
			c.update === 'available' ? el('span', { class: 'upd', title: 'newer image available' }, icon('up', 9)) : null,
			c.auto ? el('span', { class: 'auto' + (c.autoNote ? ' broken' : ''), title: c.autoNote || 'auto-update is on' }, icon('restart', 10)) : null,
			site ? siteLink(site, '') : null
		),
		el('span', { class: 'st ' + look(c) }, el('span', { class: 'lamp' }), el('span', { textContent: c.health && c.health !== 'healthy' ? c.health : c.state })),
		el('span', { class: 'num', textContent: up(c) ? pct(c.cpu) : '—' }),
		el('span', { class: 'num', textContent: up(c) ? size(c.memory) : '—' }),
		el('span', { class: 'num' + (up(c) ? '' : ' dim'), textContent: uptime(c) })
	);
}

// box is a container in the grid: a big icon in its state's colour, its name and its numbers
function box(c) {
	return el('button', { class: 'box' + (c.name === app.selected ? ' selected' : ''), title: c.name, onclick: () => go(c.name) },
		el('span', { class: 'thumb ' + look(c) },
			icon('box', 28),
			el('span', { class: 'lamp' }),
			c.update === 'available' ? el('span', { class: 'upd', title: 'newer image available' }, icon('up', 9)) : null
		),
		el('span', { class: 'box-name', textContent: c.name }),
		el('span', { class: 'box-stats', textContent: up(c) ? `${pct(c.cpu)} · ${size(c.memory)}` : c.health || c.state }),
		el('span', { class: 'box-stats', textContent: up(c) ? 'up ' + uptime(c) : uptime(c) })
	);
}

// parts are the side panels: each has its element, update() to fill it
// with the latest state, and maybe reload() for what it fetches itself
export function containerParts() {
	const parts = [];
	if (current()) {
		parts.push(details());
		if (app.state.admin) parts.push(actions(), logs());
		parts.push(history());
	}
	parts.push(machine());
	return parts;
}

function details() {
	const [list, cell] = props(['State', 'Site', 'Image', 'Update', 'Auto-update', 'Compose', 'Status', ['Uptime', true], ['Restarts', true], ['Exit code', true], ['ID', true]]);
	const cpu = meter('CPU'), memory = meter('Memory');
	const graphs = el('div', { class: 'section' });
	return {
		el: panel('Container', 'box', true, list, el('div', { class: 'section' }, el('div', { class: 'label', textContent: 'Usage' }), cpu.el, memory.el), graphs),
		update() {
			const c = current();
			if (!c) return;
			const { host, machine, updated } = app.state;
			cell.State.replaceChildren(el('span', { class: 'badge ' + look(c), textContent: c.state + (c.health ? ` · ${c.health}` : '') }));
			cell.Site.replaceChildren(...(links(c).length ? links(c).map((u) => siteLink(u)) : ['—']));
			cell.Image.textContent = c.image;
			cell.Update.replaceChildren(
				!updated ? 'checking…'
				: c.update === 'available' ? el('span', { class: 'badge starting', textContent: 'newer image' })
				: c.update === 'current' ? 'up to date'
				: 'built here'
			);
			cell['Auto-update'].textContent = c.auto ? (c.autoNote ? 'on, not working' : 'on') : 'off';
			cell.Compose.textContent = c.service ? `${c.project} / ${c.service}` : '—';
			cell.Status.textContent = c.status;
			cell.Uptime.textContent = uptime(c);
			cell.Restarts.textContent = c.restarts ?? '—';
			cell['Exit code'].textContent = up(c) ? '—' : c.code;
			cell.ID.textContent = c.id;
			cpu.set(up(c) ? c.cpu / 100 / (host.cpus || 1) : 0, up(c) ? pct(c.cpu) : '—');
			memory.set(up(c) && machine.memTotal ? c.memory / machine.memTotal : 0, up(c) ? size(c.memory) : '—');
		},
		// the graphs come separately, only for the container that's shown
		async reload() {
			const c = current();
			if (!c) return;
			if (!up(c)) return graphs.replaceChildren(el('p', { class: 'note', textContent: 'Not running.' }));
			const samples = await api(`/api/containers/${encodeURIComponent(c.name)}/history`).catch(() => []);
			graphs.replaceChildren(
				el('div', { class: 'label', textContent: 'CPU · 15 min' }), graph(samples, 'cpu', 0, pct, 48),
				el('div', { class: 'label', textContent: 'Memory · 15 min' }), graph(samples, 'mem', 0, size, 48)
			);
		}
	};
}

function actions() {
	const name = app.selected;
	const output = el('pre', { class: 'output', hidden: true });
	const error = el('p', { class: 'error' });
	const run = async (action) => {
		error.textContent = '';
		try {
			const res = await api(`/api/containers/${encodeURIComponent(name)}/${action}`, {});
			if (res.job) follow(res.job, output);
			else reload();
		} catch (e) {
			error.textContent = e.message;
		}
	};
	const buttons = {};
	for (const a of ['start', 'stop', 'restart', 'rebuild', 'pull']) {
		buttons[a] = el('button', { class: 'bw' + (a === 'stop' ? ' danger' : ''), title: a, onclick: () => run(a) }, icon(a === 'start' ? 'play' : a, 11), a[0].toUpperCase() + a.slice(1));
	}
	const auto = el('input', {
		type: 'checkbox',
		onchange: async () => {
			error.textContent = '';
			auto.disabled = true;
			await api(`/api/containers/${encodeURIComponent(name)}/auto`, { on: auto.checked }).catch((e) => (error.textContent = e.message));
			reload();
		}
	});
	const note = el('p', { class: 'note' });
	return {
		el: panel('Actions', 'play', true, el('div', { class: 'grid' }, Object.values(buttons)), el('label', { class: 'check' }, auto, 'Auto-update'), note, error, output),
		update() {
			const c = current();
			if (!c) return;
			buttons.start.disabled = up(c);
			buttons.stop.disabled = buttons.restart.disabled = !up(c);
			buttons.rebuild.disabled = buttons.pull.disabled = !c.service;
			auto.checked = c.auto;
			auto.disabled = !c.service || c.self;
			note.textContent = c.self ? 'dash can’t update itself.'
				: c.autoNote || (c.auto ? 'Updates on a new commit or a newer image, checked every 5 minutes.' : '');
		}
	};
}

// follow shows a rebuild or pull as it runs; they take minutes, so they run
// in the background and this asks how far along they are
async function follow(id, output) {
	output.hidden = false;
	for (;;) {
		const job = await api('/api/jobs/' + id).catch((e) => ({ done: true, failed: true, output: e.message }));
		output.textContent = job.output + (job.done ? (job.failed ? '\n✗ failed' : '\n✓ done') : '\n…');
		output.scrollTop = output.scrollHeight;
		if (job.done) return reload();
		await new Promise((r) => setTimeout(r, 1500));
	}
}

function logs() {
	const name = app.selected;
	const output = el('pre', { class: 'output', textContent: 'loading…' });
	const lines = el('input', { class: 'field short', type: 'number', value: 200, min: 50, max: 2000, step: 50, title: 'lines' });
	const load = async () => {
		try {
			const res = await api(`/api/containers/${encodeURIComponent(name)}/logs?lines=${lines.value}`);
			output.textContent = res.logs || '(no output)';
			output.scrollTop = output.scrollHeight;
		} catch (e) {
			output.textContent = e.message;
		}
	};
	const d = panel('Logs', 'logs', false, el('div', { class: 'inline' }, lines, el('button', { class: 'bw', onclick: load }, icon('restart', 11), 'Refresh')), output);
	d.addEventListener('toggle', () => d.open && load());
	if (d.open) load();
	return { el: d };
}

function history() {
	const list = el('div');
	return {
		el: panel('History', 'clock', false, list),
		update: () => list.replaceChildren(timeline(app.state.events.filter((e) => e.name === app.selected).slice(-12), false))
	};
}

function machine() {
	const cpu = meter('CPU'), memory = meter('Memory'), disk = meter('Disk');
	return {
		el: panel('Machine', 'server', true, cpu.el, memory.el, disk.el, el('button', { class: 'bw wide', onclick: () => go('~system') }, icon('chart', 11), 'Open system view')),
		update() {
			const m = app.state.machine;
			cpu.set((m.cpu || 0) / 100, pct(m.cpu || 0));
			memory.set(m.memTotal ? m.memUsed / m.memTotal : 0, size(m.memUsed || 0));
			disk.set(m.diskTotal ? m.diskUsed / m.diskTotal : 0, size(m.diskUsed || 0));
		}
	};
}
