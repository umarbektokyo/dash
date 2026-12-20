// the usage view: what each container used over the past hour to month

import { $, el, icon } from './dom.js';
import { pct, size, span } from './format.js';
import { api } from './api.js';
import { app } from './store.js';
import { card, graph } from './widgets.js';

const ranges = { '1h': '1 hour', '24h': '24 hours', '7d': '7 days', '30d': '30 days' };
const seconds = { '1h': 3600, '24h': 86400, '7d': 7 * 86400, '30d': 30 * 86400 };
const columns = [
	['name', 'Name'],
	['cpu', 'CPU time'],
	['memAvg', 'Mem avg'],
	['memMax', 'Mem peak'],
	['rx', 'Received'],
	['tx', 'Sent']
];

let range = '24h';
let sort = 'cpu';
let report = null; // the last answer, for the range shown
let problem = '';
let picked = ''; // the container the graphs show; the top row until one is clicked
let drawn = ''; // what is on screen, so a hovered graph isn't redrawn for nothing

export async function loadUsage() {
	const asked = range;
	try {
		const answer = await api('/api/usage?range=' + asked);
		if (asked !== range) return; // another range was picked meanwhile
		report = answer;
		problem = '';
	} catch (e) {
		problem = e.message;
	}
	renderUsage();
}

function pick(next) {
	range = next;
	report = null;
	renderUsage();
	loadUsage();
}

const rows = () => [...(report?.containers || [])].sort((a, b) => (sort === 'name' ? a.name.localeCompare(b.name) : b[sort] - a[sort]));

// arrows move through the table, 1 to 4 choose the range
export function usageKeys(e) {
	if (e.ctrlKey || e.metaKey || e.altKey) return;
	const byNumber = Object.keys(ranges)[Number(e.key) - 1];
	if (byNumber) return pick(byNumber);
	if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
	const list = rows();
	if (!list.length) return;
	e.preventDefault();
	const i = Math.max(0, list.findIndex((c) => c.name === picked));
	picked = list[Math.max(0, Math.min(list.length - 1, i + (e.key === 'ArrowDown' ? 1 : -1)))].name;
	renderUsage();
	document.querySelector('.usage-table .selected')?.scrollIntoView({ block: 'nearest' });
}

export function renderUsage() {
	const list = rows();
	const shown = list.find((c) => c.name === picked) || list[0];
	const key = [range, sort, shown?.name, report?.to, problem].join('|');
	if (key === drawn && $('usage').childElementCount) return;
	drawn = key;

	const toolbar = el('div', { class: 'usage-bar' },
		el('div', { class: 'seg' }, Object.entries(ranges).map(([r, label], i) =>
			el('button', { class: 'bw' + (r === range ? ' active' : ''), title: `Shortcut: ${i + 1}`, textContent: label, onclick: () => pick(r) }))),
		el('span', { class: 'note', textContent: since() })
	);

	if (!shown) {
		const message = problem || (report ? 'No samples in this range. Is the recorder running?' : 'Reading…');
		$('usage').replaceChildren(toolbar, el('div', { class: 'empty' }, icon('clock', 28), message));
		return;
	}

	const window = { window: seconds[range], end: report.to, label: ranges[range] };
	$('usage').replaceChildren(
		toolbar,
		el('div', { class: 'cards' },
			card(`CPU · ${shown.name}`, 'cpu', graph(shown.samples, 'cpu', 0, pct, 110, window)),
			card(`Memory · ${shown.name}`, 'server', graph(shown.samples, 'mem', 0, size, 110, window))
		),
		el('div', { class: 'usage-table' },
			el('div', { class: 'ucols list-header' }, columns.map(([k, label]) =>
				el('button', { class: k === sort ? 'active' : '', textContent: label + (k === sort ? ' ▾' : ''), onclick: () => ((sort = k), renderUsage()) }))),
			list.map((c, i) =>
				el('button', { class: 'ucols row' + (i % 2 ? ' even' : '') + (c === shown ? ' selected' : ''), onclick: () => ((picked = c.name), renderUsage()) },
					el('span', { textContent: c.name }),
					el('span', { textContent: cpuTime(c.cpu) }),
					el('span', { textContent: size(c.memAvg) }),
					el('span', { textContent: size(c.memMax) }),
					el('span', { textContent: size(c.rx) }),
					el('span', { textContent: size(c.tx) })))
		),
		el('p', { class: 'note', textContent: '↑ ↓ pick a container · 1–4 pick a range · CPU graph: 100% is one core' })
	);
}

// how far back the samples really go, when that's less than was asked for
function since() {
	if (problem) return problem;
	if (!report?.first) return '';
	const have = report.to - report.first;
	return have < seconds[range] * 0.95 ? `recorded for ${span(have)} so far` : '';
}

const cpuTime = (s) => (s < 60 ? s.toFixed(1) + 's' : s < 3600 ? `${Math.floor(s / 60)}m ${Math.floor(s % 60)}s` : span(s));
