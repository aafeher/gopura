/** Prepares the sign-in engine of scripts/serve-for-e2e.sh through its own administration, past the proxy. */
const port = Number(process.env["E2E_PORT"] ?? "38481") + 1;
const engine = `http://127.0.0.1:${String(port)}`;

let token: { value: string; until: number } | undefined;

async function signIn(): Promise<string> {
  if (token && token.until > Date.now()) return token.value;
  const answer = await fetch(
    `${engine}/realms/master/protocol/openid-connect/token`,
    {
      method: "POST",
      body: new URLSearchParams({
        grant_type: "password",
        client_id: "admin-cli",
        username: "administrator-of-e2e",
        password: "administrator-of-e2e",
      }),
    },
  );
  const { access_token: value } = (await answer.json()) as {
    access_token: string;
  };
  // It is valid for a minute.
  token = { value, until: Date.now() + 30_000 };
  return value;
}

/** Calls the administration of the realm. Returns the content of the answer, or the ID of what was created. */
export async function administer(
  method: "GET" | "POST" | "PUT" | "DELETE",
  path: string,
  body?: unknown,
): Promise<unknown> {
  const answer = await fetch(`${engine}/admin/realms/gopura${path}`, {
    method,
    headers: {
      authorization: `Bearer ${await signIn()}`,
      "content-type": "application/json",
    },
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  });
  const text = await answer.text();
  if (!answer.ok)
    throw new Error(`${method} ${path}: ${String(answer.status)} ${text}`);
  return text
    ? JSON.parse(text)
    : answer.headers.get("location")?.split("/").pop();
}
