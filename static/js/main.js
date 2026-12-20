// dash's page: loads the state every few seconds and shows it

import { $, el, icon } from './dom.js';
import { ago } from './format.js';
import { api } from './api.js';
import { app, current, go, remember, route, up } from './store.js';
import { containerParts, renderList, visible } from './containers.js';
import { renderSystem, systemParts } from './system.js';
import { loadUsage, renderUsage, usageKeys } from './usage.js';
import { loginModal, passkeysModal } from './account.js';

const views = { containers: ['Containers', 'box'], system: ['System', 'chart'], usage: ['Usage', 'clock'] };
const layouts = { list: 'List', grid: 'Grid' };

let parts = []; // the side panels now shown
let shown = ''; // what they were built for

async function refresh() {
	try {
		app.state = await api('/api/state');
		app.state.containers ||= []; // null before docker first answers
		app.state.history ||= [];
	} catch (e) {
		app.state.error = e.message;
	}
	if (!app.selected && app.state.containers.length) app.selected = app.state.containers[0].name;
	render();
	parts.forEach((p) => p.reload?.());
	if (app.view === 'usage') loadUsage();
}

function render() {
	$('containers').hidden = app.view !== 'containers';
	$('system').hidden = app.view !== 'system';
	$('usage').hidden = app.view !== 'usage';
	$('handle').hidden = $('panels').hidden = app.view === 'usage';
	renderHeader();
	renderStatus();
	if (app.view === 'usage') return renderUsage();
	if (app.view === 'containers') renderList();
	else renderSystem();
	renderPanels();
}

function renderHeader() {
	$('tabs').replaceChildren(
		...Object.entries(views).map(([view, [label, ic]]) =>
			el('button', { class: 'bw' + (view === app.view ? ' active' : ''), title: label, onclick: () => go(view === 'containers' ? app.selected : '~' + view) },
				icon(ic, 12), el('span', { class: 'wide-only', textContent: label }))
		)
	);
	$('search').hidden = $('layout').hidden = app.view !== 'containers';
	$('layout').replaceChildren(
		...Object.entries(layouts).map(([layout, label]) =>
			el('button', { class: 'bw sq' + (layout === app.layout ? ' active' : ''), title: label, onclick: () => setLayout(layout) }, icon(layout, 12))
		)
	);

	// a path like a file browser's: machine / compose project / container
	const c = current();
	const path = [app.state.name || app.state.error || 'connecting…'];
	if (app.view !== 'containers') path.push(app.view);
	else if (c?.project) path.push(c.project, c.service || c.name);
	else if (c) path.push(c.name);
	$('path').replaceChildren(icon('server', 12), ...path.flatMap((s, i) => [i ? el('i', { textContent: '/' }) : '', el('b', { textContent: s })]));

	$('account').replaceChildren(
		...(app.state.admin
			? [
				el('button', { class: 'bw', title: 'Passkeys', onclick: passkeysModal }, icon('key', 12), el('span', { class: 'wide-only', textContent: 'Passkeys' })),
				el('button', { class: 'bw', title: 'Log out', onclick: () => api('/api/logout', {}).then(refresh) }, icon('logout', 12), el('span', { class: 'wide-only', textContent: 'Log out' }))
			]
			: [el('button', { class: 'bw active', onclick: loginModal }, icon('key', 12), 'Log in')])
	);
}

function renderStatus() {
	const { containers, admin } = app.state;
	const bar = el('i', { textContent: '|' });
	$('status').replaceChildren(`${containers.length} containers`, bar, `${containers.filter(up).length} running`, bar.cloneNode(true), admin ? 'admin' : 'read only');
	tick();
}

// the side panels are built again only when what they show changes,
// so open panels, typed text and scroll positions survive the refreshes
function renderPanels() {
	const key = `${app.view}|${current()?.name}|${app.state.admin}`;
	if (key !== shown) {
		shown = key;
		parts = app.view === 'containers' ? containerParts() : systemParts();
		$('panels').replaceChildren(...parts.map((p) => p.el));
		parts.forEach((p) => p.reload?.());
	}
	update();
}

function update() {
	parts.forEach((p) => p.update?.());
}

function tick() {
	const captured = app.state.host.captured;
	$('captured').textContent = captured ? `updated ${ago(captured)} ago` : '';
}

function setLayout(layout) {
	app.layout = layout;
	remember('layout', layout);
	renderHeader();
	renderList();
}

// arrow keys move through the list, like blender's outliner
function arrows(e) {
	if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
	if (app.view !== 'containers' || e.target.tagName === 'INPUT' || !$('backdrop').hidden) return;
	const list = visible();
	const i = list.findIndex((c) => c.name === app.selected);
	const next = list[Math.max(0, Math.min(list.length - 1, i + (e.key === 'ArrowDown' ? 1 : -1)))];
	if (!next) return;
	e.preventDefault();
	go(next.name);
	document.querySelector('.row.selected, .box.selected')?.scrollIntoView({ block: 'nearest' });
}

$('search').prepend(icon('search', 12));
$('filter').addEventListener('input', renderList);
addEventListener('keydown', (e) => (e.key === 'Escape' ? ($('backdrop').hidden = true) : app.view === 'usage' ? usageKeys(e) : arrows(e)));
addEventListener('hashchange', () => (route(), render(), app.view === 'usage' && loadUsage()));
addEventListener('reload', refresh);

route();
refresh();
setInterval(refresh, 5000);
setInterval(() => (update(), tick()), 1000);
