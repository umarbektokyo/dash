// the system view: the machine itself, bigger

import { $, el, icon } from './dom.js';
import { ago, pct, size, span } from './format.js';
import { api } from './api.js';
import { app, go, reload, up } from './store.js';
import { bar, card, graph, meterRow, panel, props, tile, timeline } from './widgets.js';

export function renderSystem() {
	const { machine: m, host, disk, history, events, containers, error } = app.state;
	if (!m.memTotal) {
		$('system').replaceChildren(el('div', { class: 'empty' }, icon('server', 28), error || 'Waiting for the first reading…'));
		return;
	}
	const running = containers.filter(up);
	const cores = host.cpus || m.cores?.length || 1;

	$('system').replaceChildren(
		el('div', { class: 'tiles' }, tiles(m, cores, running)),
		el('div', { class: 'cards' },
			card('CPU', 'cpu', graph(history, 'cpu', 100, pct)),
			card('Memory', 'server', graph(history, 'mem', m.memTotal, size)),
			card('Cores', 'cpu', m.cores?.length ? m.cores.map((c, i) => meterRow('core ' + i, c / 100, pct(c))) : el('p', { class: 'note', textContent: 'measuring…' })),
			card('Docker on disk', 'disk', dockerDisk(disk)),
			card('Busiest', 'list',
				el('div', { class: 'label', textContent: 'CPU' }), busiest(running, 'cpu', (c) => c.cpu / 100 / cores, pct),
				el('div', { class: 'label', textContent: 'Memory' }), busiest(running, 'memory', (c) => c.memory / m.memTotal, size)
			),
			card('Timeline', 'clock', timeline(events.slice(-40), true))
		)
	);
}

function tiles(m, cores, running) {
	const all = app.state.containers;
	const list = [
		tile('CPU', 'cpu', pct(m.cpu), `${cores} cores`, m.cpu / 100),
		tile('Memory', 'server', size(m.memUsed), `of ${size(m.memTotal)}`, m.memUsed / m.memTotal),
		tile('Disk', 'disk', size(m.diskUsed), `of ${size(m.diskTotal)}`, m.diskTotal ? m.diskUsed / m.diskTotal : 0),
		tile('Load', 'chart', m.load[0].toFixed(2), `${m.load[1].toFixed(2)} · ${m.load[2].toFixed(2)}`, m.load[0] / cores),
		tile('Uptime', 'restart', span(m.uptime), 'since boot'),
		m.temp
			? tile('Temperature', 'cpu', m.temp.toFixed(1) + ' °C', m.temp > 80 ? 'throttling soon' : 'soc', m.temp / 85)
			: tile('Containers', 'box', `${running.length} / ${all.length}`, 'running', all.length ? running.length / all.length : 0)
	];
	const t = app.state.tunnel;
	if (t) list.push(tunnelTile(t));
	if (m.swapTotal) list.push(tile('Swap', 'disk', size(m.swapUsed), `of ${size(m.swapTotal)}`, m.swapUsed / m.swapTotal));
	return list;
}

// the tunnel's connections to cloudflare say more than docker's health check, when known
function tunnelTile(t) {
	const ok = t.state === 'running' && (t.connections >= 0 ? t.connections > 0 : t.health !== 'unhealthy');
	const value = ok ? (t.health === 'starting' ? 'connecting' : 'up') : t.state === 'missing' ? 'missing' : 'down';
	const sub = t.connections >= 0 ? `${t.connections} connections to cloudflare` : t.health ? `${t.name} · ${t.health}` : t.name;
	return tile('Tunnel', 'cloud', value, sub, ok ? undefined : 1);
}

function dockerDisk(d) {
	const parts = [['Images', d.images], ['Containers', d.containers], ['Volumes', d.volumes], ['Build cache', d.cache]];
	const total = parts.reduce((sum, [, n]) => sum + (n || 0), 0);
	return [
		...parts.map(([label, n]) => meterRow(label, total ? (n || 0) / total : 0, size(n || 0), true)),
		el('p', { class: 'note', textContent: d.checked ? `${size(total)} in all, checked ${ago(d.checked)} ago` : 'checking…' })
	];
}

function busiest(running, key, frac, format) {
	return [...running]
		.sort((a, b) => b[key] - a[key])
		.slice(0, 5)
		.map((c) => el('button', { class: 'meter link', onclick: () => go(c.name) }, el('span', { class: 'name', textContent: c.name }), bar(frac(c)), el('span', { class: 'val', textContent: format(c[key]) })));
}

// side panels for the system view
export function systemParts() {
	const parts = [docker()];
	if (app.state.admin) parts.push(cleanUp(), checks());
	return parts;
}

function docker() {
	const [list, cell] = props([['Engine', true], 'Arch', ['CPUs', true], ['Running', true], 'Host', 'Updates', 'Alerts']);
	return {
		el: panel('Docker', 'box', true, list),
		update() {
			const { host, containers, updated, alerts } = app.state;
			const newer = containers.filter((c) => c.update === 'available').length;
			cell.Engine.textContent = host.version || '—';
			cell.Arch.textContent = host.arch || '—';
			cell.CPUs.textContent = host.cpus || '—';
			cell.Running.textContent = `${containers.filter(up).length} / ${containers.length}`;
			cell.Host.textContent = host.name || '—';
			cell.Updates.textContent = updated ? `${newer ? newer + ' available' : 'all current'}, checked ${ago(updated)} ago` : 'not checked yet';
			cell.Alerts.textContent = alerts ? 'on, through ntfy' : 'off';
		}
	};
}

// button runs one admin request and shows its answer
function button(label, ic, path, result, cls = '') {
	const b = el('button', {
		class: 'bw ' + cls,
		onclick: async () => {
			b.disabled = true;
			result.textContent = '…';
			try {
				result.textContent = (await api(path, {})).message;
				reload();
			} catch (e) {
				result.textContent = e.message;
			}
			b.disabled = false;
		}
	}, icon(ic, 11), label);
	return b;
}

function cleanUp() {
	const result = el('p', { class: 'note', textContent: 'Removes unused images and build cache.' });
	return { el: panel('Clean up', 'trash', true, button('Free disk space', 'trash', '/api/prune', result, 'wide'), result) };
}

function checks() {
	const result = el('p', { class: 'note' });
	return {
		el: panel('Checks', 'bell', true,
			el('div', { class: 'grid two' }, button('Check updates', 'up', '/api/updates/check', result), button('Test alert', 'bell', '/api/alerts/test', result)),
			el('button', { class: 'bw wide danger', onclick: () => api('/api/logout/everywhere', {}).then(reload, (e) => (result.textContent = e.message)) }, icon('logout', 11), 'Log out everywhere'),
			result
		)
	};
}
