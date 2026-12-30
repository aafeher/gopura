/** Without accents and capital letters, so that "arviz" finds "Árvíz". */
const plain = (text: string) =>
  text.normalize("NFD").replaceAll(/\p{M}/gu, "").toLowerCase();

/** Whether every word of the search is in one of the texts. */
export function finds(search: string, texts: string[]): boolean {
  const among = texts.map(plain);
  return plain(search)
    .split(/\s+/)
    .every((word) => among.some((text) => text.includes(word)));
}
