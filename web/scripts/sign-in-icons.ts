// Prints the styles that show our icons in place of those that the sign-in pages name. scripts/generate-theme.sh uses it.
import { icons } from "@iconify-json/lucide";

// The names in the pages of the sign-in engine, and ours for the same thing.
const names = {
  "angle-down": "chevron-down",
  "angle-right": "chevron-right",
  bell: "bell",
  check: "check",
  "check-circle": "circle-check",
  copy: "copy",
  download: "download",
  "exclamation-circle": "circle-exclamation-point",
  "exclamation-triangle": "triangle-exclamation-point",
  eye: "eye",
  "eye-slash": "eye-off",
  "info-circle": "info",
  key: "key-round",
  list: "list",
  mobile: "smartphone",
  print: "printer",
  "share-square": "external-link",
  "sync-alt": "rotate-ccw",
  unlock: "lock-keyhole",
};

for (const [name, own] of Object.entries(names)) {
  const body = icons.icons[own]?.body;
  if (!body) throw new Error(`Lucide has no icon "${own}".`);
  const image = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">${body.replaceAll('stroke-width="2"', 'stroke-width="1.75"')}</svg>`;
  console.log(
    `.fa-${name} {\n  --icon: url("data:image/svg+xml,${encodeURIComponent(image)}");\n}`,
  );
}
