#!/usr/bin/env bash
# Copies what the sign-in pages share with the portal into the theme below the given folder: colors, fonts, icons and the
# choice between dark and light. The image of the sign-in engine is built without the interface, so it needs copies.
# Also writes the e-mails of the engine from the texts in locales/, and the page that those of the portal use.
set -euo pipefail
theme=$(cd "$1/keycloak/theme/gopura/login" && pwd)
mail=$(cd "$1/internal/mail" && pwd)
cd "$(dirname "$0")/../web"

new=$(mktemp -d)
trap 'rm -rf "$new"' EXIT
mkdir -p "$new/css" "$new/fonts" "$new/img" "$new/js"

cp src/styles/tokens.css "$new/css/"
cp public/theme.js "$new/js/"
cp public/icon.svg "$new/img/"
for font in inter jetbrains-mono; do
  package=node_modules/@fontsource-variable/$font
  cp "$package"/files/"$font"-*-wght-normal.woff2 "$new/fonts/"
  cp "$package/LICENSE" "$new/fonts/$font-LICENSE.txt"
  sed 's|url(\./files/|url(../fonts/|' "$package/index.css" >>"$new/css/fonts.css"
done
node scripts/sign-in-icons.ts >"$new/css/icons.css"

# The address of a file changes with its content.
sum() {
  cksum <"$1" | cut -d ' ' -f 1
}
echo ":root { --logo: url(\"../img/icon.svg?v=$(sum "$new/img/icon.svg")\"); }" >>"$new/css/icons.css"
for font in "$new"/fonts/*.woff2; do
  name=${font##*/}
  sed "s|$name|$name?v=$(sum "$font")|" "$new/css/fonts.css" >"$new/numbered"
  mv "$new/numbered" "$new/css/fonts.css"
done

rm -rf "$theme/resources/fonts"
# Not "mv": it would keep the restricted rights of a temporary file.
cp -R "$new/." "$theme/resources/"

for file in css/tokens.css css/fonts.css css/icons.css css/gopura.css js/theme.js js/accessibility.js img/icon.svg; do
  sed "s|${file}[^ ]*|$file?v=$(sum "$theme/resources/$file")|" "$theme/theme.properties" >"$new/properties"
  cat "$new/properties" >"$theme/theme.properties"
done

rm -rf "$theme/../email/messages"
mkdir "$theme/../email/messages"
for folder in ../locales/*/; do
  language=$(basename "$folder")
  node scripts/sign-in-mail.ts "$language" >"$theme/../email/messages/messages_$language.properties"
done
node scripts/sign-in-mail.ts >"$mail/page.html"
