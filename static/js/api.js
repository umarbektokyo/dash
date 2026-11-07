// talking to dash, and to the browser's passkeys

export async function api(path, body) {
	const options = body === undefined ? {} : { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) };
	const res = await fetch(path, options);
	const data = await res.json().catch(() => ({}));
	if (!res.ok) throw new Error(data.error || res.statusText);
	return data;
}

// WebAuthn speaks bytes, dash speaks base64url
const b64 = {
	encode: (buf) => btoa(String.fromCharCode(...new Uint8Array(buf))).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, ''),
	decode: (s) => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/') + '='.repeat((4 - (s.length % 4)) % 4)), (c) => c.charCodeAt(0))
};

export async function login() {
	const { challenge, rpId } = await api('/api/login/begin', {});
	const cred = await navigator.credentials.get({
		publicKey: { challenge: b64.decode(challenge), rpId, userVerification: 'required', timeout: 60000 }
	});
	const r = cred.response;
	await api('/api/login/finish', {
		challenge,
		assertion: {
			id: cred.id,
			response: { clientDataJSON: b64.encode(r.clientDataJSON), authenticatorData: b64.encode(r.authenticatorData), signature: b64.encode(r.signature) }
		}
	});
}

// register makes a passkey on this device; the first one needs the setup code
export async function register(name, code = '') {
	const { challenge, rpId, exclude } = await api('/api/register/begin', { code });
	const cred = await navigator.credentials.create({
		publicKey: {
			challenge: b64.decode(challenge),
			rp: { id: rpId, name: rpId },
			user: { id: new TextEncoder().encode('umarbek'), name: 'umarbek', displayName: 'Umarbek' },
			pubKeyCredParams: [-7, -8, -257].map((alg) => ({ type: 'public-key', alg })), // ES256, Ed25519, RS256
			authenticatorSelection: { residentKey: 'required', userVerification: 'required' },
			excludeCredentials: (exclude || []).map((id) => ({ type: 'public-key', id: b64.decode(id) })),
			attestation: 'none',
			timeout: 60000
		}
	});
	const r = cred.response;
	await api('/api/register/finish', {
		code,
		challenge,
		name,
		assertion: { id: cred.id, response: { clientDataJSON: b64.encode(r.clientDataJSON), attestationObject: b64.encode(r.attestationObject) } }
	});
}
