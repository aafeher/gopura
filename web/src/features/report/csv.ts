/** Where numbers have a decimal comma, spreadsheets expect a semicolon between the cells. */
export const separatorOf = (language: string): "," | ";" =>
  new Intl.NumberFormat(language).format(0.5).includes(",") ? ";" : ",";

/**
 * Rows as a file for spreadsheets, quoted as in RFC 4180. The mark at the beginning says that it is UTF-8.
 * A spreadsheet would run a name that looks like a formula, so that one gets an apostrophe in front.
 */
export function csvOf(rows: string[][], separator: "," | ";"): string {
  const cell = (value: string) => {
    const safe = /^[=+\-@\t\r]/.test(value) ? `'${value}` : value;
    return /[",;\r\n]/.test(safe) ? `"${safe.replaceAll('"', '""')}"` : safe;
  };
  return `\uFEFF${rows.map((row) => `${row.map(cell).join(separator)}\r\n`).join("")}`;
}

/** Gives the browser a file to save. */
export function save(name: string, content: string): void {
  const address = URL.createObjectURL(
    new Blob([content], { type: "text/csv;charset=utf-8" }),
  );
  const link = document.createElement("a");
  link.href = address;
  link.download = name;
  link.click();
  URL.revokeObjectURL(address);
}
