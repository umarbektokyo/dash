// numbers and times, the way the page shows them

export function size(bytes) {
	if (bytes >= 1 << 30) return (bytes / (1 << 30)).toFixed(1) + ' GB';
	if (bytes >= 1 << 20) return (bytes / (1 << 20)).toFixed(0) + ' MB';
	return (bytes / 1024).toFixed(0) + ' kB';
}

// a duration in seconds: 42s, 5m, 3h 12m, 4d 2h
export function span(seconds) {
	const s = Math.max(0, Math.floor(seconds));
	if (s < 60) return s + 's';
	if (s < 3600) return Math.floor(s / 60) + 'm';
	if (s < 86400) return Math.floor(s / 3600) + 'h ' + Math.floor((s % 3600) / 60) + 'm';
	return Math.floor(s / 86400) + 'd ' + Math.floor((s % 86400) / 3600) + 'h';
}

// how long ago a unix time was
export const ago = (t) => span(Date.now() / 1000 - t);

export const pct = (n) => n.toFixed(1) + '%';
