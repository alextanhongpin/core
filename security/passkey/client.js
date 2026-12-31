// Browser client for the passkey handler. It finds the other routes next to
// its own URL, so it works under any mount path.

export class PasskeyError extends Error {
  constructor(code, status) {
    super(`passkey: ${code}`);
    this.name = "PasskeyError";
    this.code = code;
    this.status = status;
  }
}

export const isSupported = () =>
  typeof globalThis.PublicKeyCredential?.parseCreationOptionsFromJSON === "function" &&
  typeof PublicKeyCredential.parseRequestOptionsFromJSON === "function";

// register adds a passkey to the user who is logged in.
export async function register({ signal } = {}) {
  const { publicKey } = await post("register/begin", undefined, signal);
  const credential = await navigator.credentials.create({
    publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(publicKey),
    signal,
  });
  return post("register/finish", credential, signal);
}

// login returns what the server's OnLogin wrote, or undefined.
//
// With autofill, passkeys are offered in the form field that has
// autocomplete="username webauthn", and the promise stays pending until the
// user picks one. Abort the signal before you start another ceremony.
export async function login({ autofill = false, signal } = {}) {
  const { publicKey } = await post("login/begin", undefined, signal);
  const credential = await navigator.credentials.get({
    publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(publicKey),
    mediation: autofill ? "conditional" : "optional",
    signal,
  });
  return post("login/finish", credential, signal);
}

async function post(path, body, signal) {
  const response = await fetch(new URL(path, import.meta.url), {
    method: "POST",
    credentials: "include",
    headers: body ? { "Content-Type": "application/json" } : {},
    body: body && JSON.stringify(body),
    signal,
  });
  const text = await response.text();
  let data;
  try {
    data = text ? JSON.parse(text) : undefined;
  } catch {
    data = text;
  }
  if (!response.ok) {
    throw new PasskeyError(data?.error ?? "unknown", response.status);
  }
  return data;
}
