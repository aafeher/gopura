/** Reads what the mail server of scripts/serve-for-e2e.sh has received. */
const port = Number(process.env["E2E_PORT"] ?? "28481") + 4;
const server = `http://127.0.0.1:${String(port)}/api/v1`;

export interface Message {
  From: { Name: string; Address: string };
  Subject: string;
  HTML: string;
  Text: string;
}

async function read(path: string): Promise<unknown> {
  const answer = await fetch(`${server}${path}`);
  if (!answer.ok) throw new Error(`${path}: ${String(answer.status)}`);
  return answer.json();
}

/** Returns the messages for an address, the newest first. */
export async function received(address: string): Promise<Message[]> {
  const { messages } = (await read(
    `/search?query=${encodeURIComponent(`to:"${address}"`)}`,
  )) as { messages: { ID: string }[] };
  return Promise.all(
    messages.map(({ ID }) => read(`/message/${ID}`) as Promise<Message>),
  );
}

/** Waits for a message, for ten seconds at most. If a subject is given, the message has to contain it there. */
export async function message(address: string, subject = ""): Promise<Message> {
  for (let tries = 50; tries > 0; tries--) {
    const newest = (await received(address)).find(({ Subject }) =>
      Subject.includes(subject),
    );
    if (newest) return newest;
    await new Promise((resolve) => setTimeout(resolve, 200));
  }
  throw new Error(`No message for ${address}.`);
}

/** Returns the address behind the button. */
export function link({ HTML }: Message): string {
  const address = /<a href="([^"]+)"/.exec(HTML)?.[1];
  if (!address) throw new Error("The message has no link.");
  return address.replaceAll("&amp;", "&");
}
