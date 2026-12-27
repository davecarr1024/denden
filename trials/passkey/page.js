'use strict';

const enrol = document.getElementById('enrol');
const approve = document.getElementById('approve');
const result = document.getElementById('result');

const toBase64 = (buffer) => btoa(String.fromCharCode(...new Uint8Array(buffer)));
const fromBase64 = (text) => Uint8Array.from(atob(text), (c) => c.charCodeAt(0));

async function send(path, body) {
  const response = await fetch(path, {
    method: 'POST',
    headers: {'Content-Type': 'application/json'},
    body: JSON.stringify(body),
  });
  result.textContent = await response.text();
  return response.ok;
}

// Runs one button's work, and shows the browser's own words if it fails: they are
// a result of the trial.
function onClick(button, work) {
  button.addEventListener('click', async () => {
    enrol.disabled = approve.disabled = true;
    result.textContent = 'Waiting for you...';
    try {
      await work();
    } catch (error) {
      result.textContent = `FAILED: ${error.name}: ${error.message}`;
    }
    enrol.disabled = false;
    approve.disabled = !approve.dataset.credential;
  });
}

onClick(enrol, async () => {
  const credential = await navigator.credentials.create({publicKey: {
    rp: {id: 'localhost', name: 'Denden trial'},
    // A new id each time, so that no other passkey for localhost is replaced.
    user: {id: crypto.getRandomValues(new Uint8Array(16)), name: 'Denden trial', displayName: 'Denden trial'},
    // Not checked: a new key proves nothing by itself, and is trusted because the
    // owner made it.
    challenge: crypto.getRandomValues(new Uint8Array(32)),
    pubKeyCredParams: [{type: 'public-key', alg: -7}], // ES256
    // This laptop's own passkeys, not a phone or a security key.
    authenticatorSelection: {authenticatorAttachment: 'platform', userVerification: 'required'},
    attestation: 'none',
  }});
  const id = toBase64(credential.rawId);
  if (await send('/key', {credentialId: id, spki: toBase64(credential.response.getPublicKey())})) {
    approve.dataset.credential = id;
  }
});

onClick(approve, async () => {
  // The challenge comes from the text on the page, and never from the server, so
  // what is read and what is signed cannot differ.
  const statement = document.getElementById('statement').textContent;
  const challenge = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(statement));
  const {response} = await navigator.credentials.get({publicKey: {
    challenge,
    rpId: 'localhost',
    allowCredentials: [{type: 'public-key', id: fromBase64(approve.dataset.credential)}],
    userVerification: 'required',
  }});
  await send('/approval', {
    statement,
    clientDataJSON: toBase64(response.clientDataJSON),
    authenticatorData: toBase64(response.authenticatorData),
    signature: toBase64(response.signature),
  });
});

approve.disabled = !approve.dataset.credential;
