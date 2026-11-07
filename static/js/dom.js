// building elements. Text is only ever set as text, never as html, so a
// container's name can't inject anything.

export const $ = (id) => document.getElementById(id);

export function el(tag, props = {}, ...children) {
	const e = document.createElement(tag);
	for (const [k, v] of Object.entries(props)) {
		if (k === 'class') e.className = v;
		else if (k.startsWith('on')) e.addEventListener(k.slice(2), v);
		else if (v !== undefined && v !== false) e[k] = v;
	}
	e.append(...children.flat().filter((c) => c != null && c !== false));
	return e;
}

export function svg(tag, attrs) {
	const e = document.createElementNS('http://www.w3.org/2000/svg', tag);
	for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
	return e;
}

// line icons on a 24 unit grid
const icons = {
	bell: 'M6 16V11a6 6 0 0 1 12 0v5l2 2H4zM10 21h4',
	box: 'M21 8l-9-5-9 5v8l9 5 9-5zM3 8l9 5 9-5M12 13v8',
	chart: 'M4 20V4M4 20h16M8 16l4-5 3 3 5-7',
	chevron: 'M9 6l6 6-6 6',
	clock: 'M12 21a9 9 0 1 1 0-18 9 9 0 0 1 0 18zM12 7v5l3 2',
	cloud: 'M7 18a5 5 0 1 1 1-9.9A6 6 0 0 1 19.5 10 4 4 0 0 1 18 18z',
	cpu: 'M7 7h10v10H7zM10 3v4M14 3v4M10 17v4M14 17v4M3 10h4M3 14h4M17 10h4M17 14h4',
	disk: 'M4 6c0-1.7 3.6-3 8-3s8 1.3 8 3v12c0 1.7-3.6 3-8 3s-8-1.3-8-3zM4 6c0 1.7 3.6 3 8 3s8-1.3 8-3M4 12c0 1.7 3.6 3 8 3s8-1.3 8-3',
	folder: 'M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z',
	grid: 'M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z',
	key: 'M8 11a4 4 0 1 0 0 8 4 4 0 0 0 0-8zM11 12l9-9M17 6l3 3',
	link: 'M14 4h6v6M20 4l-9 9M18 14v6H4V6h6',
	list: 'M8 6h12M8 12h12M8 18h12M4 6h.01M4 12h.01M4 18h.01',
	logout: 'M15 4h4v16h-4M10 8l-4 4 4 4M6 12h10',
	logs: 'M4 17l6-5-6-5M12 19h8',
	play: 'M7 4l13 8-13 8z',
	plus: 'M12 5v14M5 12h14',
	pull: 'M12 4v12M6 10l6 6 6-6M4 20h16',
	rebuild: 'M12 3l9 5-9 5-9-5zM3 13l9 5 9-5',
	restart: 'M3 12a9 9 0 1 0 3-6.7M3 4v5h5',
	search: 'M10 17a7 7 0 1 1 0-14 7 7 0 0 1 0 14zM21 21l-6-6',
	server: 'M4 4h16v6H4zM4 14h16v6H4zM8 7h.01M8 17h.01',
	stop: 'M6 6h12v12H6z',
	trash: 'M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13',
	up: 'M12 19V5M6 11l6-6 6 6',
	x: 'M6 6l12 12M18 6L6 18'
};

export function icon(name, size = 14, cls = '') {
	const s = svg('svg', { width: size, height: size, viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor', 'stroke-width': 2, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' });
	if (cls) s.setAttribute('class', cls);
	s.append(svg('path', { d: icons[name] }));
	return s;
}
