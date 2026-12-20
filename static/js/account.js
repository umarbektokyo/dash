// logging in, in a modal so it's out of everyone's way

import { el, icon } from './dom.js';
import { api } from './api.js';
import { app, reload } from './store.js';
import { modal } from './widgets.js';

export function loginModal() {
	if (!app.state.login) {
		modal('Log in', 'key', el('p', { class: 'note', textContent: 'No password is set. Set DASH_PASSWORD and restart dash.' }));
		return;
	}
	const error = el('p', { class: 'error' });
	const password = el('input', { class: 'field', type: 'password', name: 'password', autocomplete: 'current-password', required: true });
	// a real form, so password managers offer to fill it and enter submits it
	const form = el('form', {
		onsubmit: (e) => {
			e.preventDefault();
			error.textContent = '';
			api('/api/login', { password: password.value }).then(() => (close(), reload()), (err) => (error.textContent = err.message));
		}
	},
		el('input', { type: 'text', name: 'username', autocomplete: 'username', value: 'dash', hidden: true }),
		el('label', { class: 'modal-label', textContent: 'Password' }), password,
		el('button', { class: 'bw active wide submit' }, icon('key', 11), 'Log in'),
		error
	);
	const close = modal('Log in', 'key', el('p', { class: 'note', textContent: 'Everyone can look. Changing things needs the password.' }), form);
	password.focus();
}
