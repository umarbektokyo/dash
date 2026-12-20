// the building blocks every view uses: bars, graphs, panels, the modal

import { $, el, icon, svg } from './dom.js';
import { ago } from './format.js';
import { go } from './store.js';

// bar is a thin meter; it warms up near full, unless it's a share of a whole
export function bar(frac, plain = false) {
	const level = plain ? '' : frac > 0.9 ? ' hot' : frac > 0.75 ? ' warm' : '';
	const fill = el('div', { class: 'fill' + level });
	fill.style.width = Math.min(100, Math.max(0, frac * 100)).toFixed(1) + '%';
	return el('div', { class: 'track' }, fill);
}

// meterRow is a label, a bar and a value
export function meterRow(label, frac, value, plain) {
	return el('div', { class: 'meter' }, el('span', { class: 'name', textContent: label }), bar(frac, plain), el('span', { class: 'val', textContent: value }));
}

// meter is a meterRow that can be set again later
export function meter(label) {
	const row = el('div', { class: 'meter' });
	return { el: row, set: (frac, value) => row.replaceChildren(...meterRow(label, frac, value).childNodes) };
}

// graph draws samples of the last 15 minutes, or of span: {window, end, label};
// hovering shows the value under the cursor
export function graph(samples, key, top, format, height = 90, span = {}) {
	const W = 600, H = 100, window = span.window || 15 * 60;
	const end = span.end || (samples.length ? samples.at(-1).t : Date.now() / 1000);
	const max = top || Math.max(1e-9, ...samples.map((s) => s[key])) * 1.25;
	const points = samples.map((s) => [((s.t - (end - window)) / window) * W, H - Math.min(1, s[key] / max) * H].map((n) => n.toFixed(1)));

	const plot = svg('svg', { viewBox: `0 0 ${W} ${H}`, preserveAspectRatio: 'none', class: 'graph-svg' });
	for (const y of [25, 50, 75]) plot.append(svg('line', { x1: 0, x2: W, y1: y, y2: y, class: 'grid-line' }));
	if (points.length > 1) {
		const line = points.join(' ');
		plot.append(svg('polygon', { points: `${points[0][0]},${H} ${line} ${points.at(-1)[0]},${H}`, class: 'area' }));
		plot.append(svg('polyline', { points: line, class: 'line' }));
	}

	const tip = el('span', { class: 'tip', hidden: true });
	const box = el('div', { class: 'graph' },
		plot,
		el('span', { class: 'axis top', textContent: format(max) }),
		el('span', { class: 'axis now', textContent: format(samples.length ? samples.at(-1)[key] : 0) }),
		el('span', { class: 'axis left', textContent: span.label || '15 min' }),
		tip
	);
	box.style.height = height + 'px';
	box.addEventListener('mousemove', (e) => {
		if (!samples.length) return;
		const r = box.getBoundingClientRect();
		const t = end - window + ((e.clientX - r.left) / r.width) * window;
		const s = samples.reduce((a, b) => (Math.abs(b.t - t) < Math.abs(a.t - t) ? b : a));
		tip.hidden = false;
		tip.textContent = `${format(s[key])} · ${ago(s.t)} ago`;
		tip.style.left = Math.min(r.width - 120, Math.max(0, e.clientX - r.left - 60)) + 'px';
	});
	box.addEventListener('mouseleave', () => (tip.hidden = true));
	return box;
}

// which panels are open, kept when the panels are built again
const opened = new Map();

// panel is a blender panel: a header with a disclosure triangle, and a body
export function panel(title, ic, open, ...body) {
	const d = el('details', { class: 'bp', open: opened.get(title) ?? open },
		el('summary', {}, icon('chevron', 10, 'disc'), icon(ic, 12, 'ic'), title),
		el('div', { class: 'bp-body' }, ...body)
	);
	d.addEventListener('toggle', () => opened.set(title, d.open));
	return d;
}

// props is a list of labels and values; it returns the list and its value cells by label.
// a row is a label, or [label, true] for a number
export function props(rows) {
	const cells = {};
	const list = el('dl', { class: 'props' },
		rows.flatMap((row) => {
			const [label, num] = [row].flat();
			cells[label] = el('dd', { class: num ? 'num' : '' });
			return [el('dt', { textContent: label }), cells[label]];
		})
	);
	return [list, cells];
}

export function card(title, ic, ...body) {
	return el('section', { class: 'card' }, el('div', { class: 'card-header' }, icon(ic, 12), title), el('div', { class: 'card-body' }, ...body));
}

export function tile(label, ic, value, sub, frac) {
	return el('div', { class: 'tile' },
		el('div', { class: 'label' }, icon(ic, 11), label),
		el('div', { class: 'big', textContent: value }),
		el('div', { class: 'sub', textContent: sub }),
		frac === undefined ? null : bar(frac)
	);
}

export function siteLink(url, label = url.replace(/^https?:\/\//, '')) {
	return el('a', { class: 'site', href: url, target: '_blank', rel: 'noopener noreferrer', title: url, onclick: (e) => e.stopPropagation() }, icon('link', 11), label);
}

// timeline lists events newest first; withName adds each container's name
export function timeline(events, withName) {
	if (!events.length) return el('p', { class: 'note', textContent: 'Nothing happened yet.' });
	return el('ul', { class: 'timeline' },
		[...events].reverse().map((e) =>
			el('li', { class: 'ev' + (e.bad ? ' bad' : '') },
				el('span', { class: 'when', textContent: ago(e.t), title: new Date(e.t * 1000).toLocaleString() }),
				withName ? el('button', { class: 'who', textContent: e.name, onclick: () => go(e.name) }) : null,
				el('span', { class: 'what', textContent: e.action + (e.detail ? ' · ' + e.detail : '') })
			)
		)
	);
}

// modal opens a window over the page and returns how to close it
export function modal(title, ic, ...body) {
	const backdrop = $('backdrop');
	const close = () => (backdrop.hidden = true);
	backdrop.replaceChildren(
		el('div', { class: 'modal', onclick: (e) => e.stopPropagation() },
			el('div', { class: 'modal-header' }, icon(ic, 12), title, el('button', { class: 'bw sq close', title: 'Close', onclick: close }, icon('x', 11))),
			el('div', { class: 'modal-body' }, ...body)
		)
	);
	backdrop.onclick = close;
	backdrop.hidden = false;
	backdrop.querySelector('input, .bw.active')?.focus();
	return close;
}
