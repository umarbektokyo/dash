// what the page knows, and what it shows

// choices this browser remembers, when it lets us
function saved(key, fallback) {
	try {
		return JSON.parse(localStorage.getItem('dash.' + key)) ?? fallback;
	} catch {
		return fallback;
	}
}
export function remember(key, value) {
	try {
		localStorage.setItem('dash.' + key, JSON.stringify(value));
	} catch {}
}

export const app = {
	state: { containers: [], host: {}, machine: {}, history: [], disk: {}, events: [], admin: false, setup: false },
	view: 'containers', // or 'system', or 'usage'
	selected: '', // the selected container's name
	layout: new URLSearchParams(location.search).get('layout') || saved('layout', 'list'), // or 'grid'; ?layout=grid links to it
	collapsed: new Set(saved('collapsed', [])) // compose projects folded away
};

// the address says what's shown: #~system, or #name for a container
export function route() {
	const hash = decodeURIComponent(location.hash.slice(1));
	app.view = hash === '~system' ? 'system' : hash === '~usage' ? 'usage' : 'containers';
	if (app.view === 'containers' && hash) app.selected = hash;
}

// go shows a container, or the system view with '~system', without
// adding a step to the back button for every click
export function go(hash) {
	history.replaceState(null, '', '#' + encodeURIComponent(hash).replace('%7E', '~'));
	dispatchEvent(new HashChangeEvent('hashchange'));
}

// reload asks for fresh state right away, after something changed
export const reload = () => dispatchEvent(new Event('reload'));

export const current = () => app.state.containers.find((c) => c.name === app.selected);

export const up = (c) => c.state === 'running';
