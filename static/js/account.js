// logging in and managing passkeys, in a modal so they're out of everyone's way

import { el, icon } from './dom.js';
import { ago } from './format.js';
import { api, login, register } from './api.js';
import { app, reload } from './store.js';
import { modal } from './widgets.js';

export function loginModal() {
	const error = el('p', { class: 'error' });
	const fail = (e) => (error.textContent = e.message);
	let close;
	const done = () => (close(), reload());

	// until the first passkey exists, logging in means making one with the setup code
	if (app.state.setup) {
		const code = el('input', { class: 'field', placeholder: 'setup code from the logs', autocomplete: 'off' });
		const name = el('input', { class: 'field', placeholder: 'name for this passkey', value: 'first passkey' });
		close = modal('Set up', 'key',
			el('p', { class: 'note', textContent: 'No passkey yet. The setup code is in the container logs.' }),
			el('label', { class: 'modal-label', textContent: 'Setup code' }), code,
			el('label', { class: 'modal-label', textContent: 'Name' }), name,
			el('button', { class: 'bw active wide submit', onclick: () => register(name.value, code.value.trim()).then(done, fail) }, icon('plus', 11), 'Create passkey'),
			error
		);
		return;
	}
	close = modal('Log in', 'key',
		el('p', { class: 'note', textContent: 'Everyone can look. Changing things needs a passkey.' }),
		el('button', { class: 'bw active wide submit', onclick: () => login().then(done, fail) }, icon('key', 11), 'Log in with a passkey'),
		error
	);
}

export function passkeysModal() {
	const list = el('ul', { class: 'keys' });
	const error = el('p', { class: 'error' });
	const fail = (e) => (error.textContent = e.message);

	const load = async () => {
		const keys = await api('/api/passkeys').catch(() => []);
		list.replaceChildren(
			...keys.map((k) =>
				el('li', { class: 'passkey' },
					icon('key', 12),
					el('span', { textContent: k.Name || 'passkey' }),
					el('span', { class: 'when', textContent: k.Used ? ago(k.Used) + ' ago' : 'never used' }),
					el('button', { class: 'bw sq danger', title: 'Remove', disabled: keys.length === 1, onclick: () => api('/api/passkeys/remove', { ID: k.ID }).then(load, fail) }, icon('x', 11))
				)
			)
		);
	};

	const name = el('input', { class: 'field', placeholder: 'name, e.g. iphone' });
	const close = modal('Passkeys', 'key',
		list,
		el('label', { class: 'modal-label', textContent: 'Add one for this device' }),
		el('div', { class: 'inline' }, name, el('button', { class: 'bw', onclick: () => register(name.value).then(load, fail) }, icon('plus', 11), 'Add')),
		el('button', { class: 'bw danger wide submit', onclick: () => api('/api/logout/everywhere', {}).then(() => (close(), reload()), fail) }, icon('logout', 11), 'Log out everywhere'),
		error
	);
	load();
}
