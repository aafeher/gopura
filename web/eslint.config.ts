import prettier from "eslint-config-prettier/flat";
import vue from "eslint-plugin-vue";
import { defineConfig, globalIgnores } from "eslint/config";
import ts from "typescript-eslint";

const onlyClient = "Only src/api/client.ts talks to the API.";

// Classes that name a side which changes with the direction of writing.
const fixedSide =
  "(^|[\\s:!])-?((scroll-)?[mp][lr]|left|right|(float|clear|text|border|rounded)-(l|r|tl|tr|bl|br|left|right))(-|\\s|!|$)";
// Classes with a value of their own: "bg-[#fff]", "bg-(--name)", "[color:red]". Conditions such as "data-[state=open]:" may stay.
const ownValue = "(-[[(][^\\])]*[\\])]|(^|[\\s:!])\\[[^\\]]*\\])(?!:)";

const inScripts = [
  {
    selector: "ImportExpression[source.value='openapi-fetch']",
    message: onlyClient,
  },
  {
    selector:
      "AssignmentExpression > MemberExpression.left[property.name=/^(inner|outer)HTML$/]",
    message: "HTML from data can run foreign code.",
  },
];

const onlyTranslated = "Texts belong to locales/. Use t() from src/i18n.";
// What a person reads or hears, as an attribute or as a property of an object.
const readable =
  "/^(label|title|description|placeholder|alt|text|message|(aria-?|loading-?|empty-?)(label|text|description|placeholder|roledescription|valuetext))$/i";
// Except for "ui", where the parts of a component have the same names and get classes.
const readableProperty = ["name", "value"].map(
  (kind) =>
    `Property[key.${kind}=${readable}]:not(VAttribute[key.argument.name='ui'] *, Property[key.name='ui'] *)`,
);
const choice =
  ":matches(ConditionalExpression, LogicalExpression, BinaryExpression[operator='+'], TSAsExpression)";
// Finds the usual forms: a text given directly, as one of several, or put together. Not every way to write one.
const textIn = (places: string[]) =>
  places.flatMap((place) =>
    ["", `> ${choice}`, `> ${choice} > ${choice}`].flatMap((path) =>
      [
        "> Literal[value=/\\p{L}/u]",
        "> TemplateLiteral > TemplateElement[value.raw=/\\p{L}/u]",
      ].map((text) => ({
        selector: `${place} ${path} ${text}`,
        message: onlyTranslated,
      })),
    ),
  );

export default defineConfig(
  globalIgnores([
    "dist/",
    "public/",
    "src/api/generated/",
    "playwright-report/",
    "test-results/",
  ]),
  ts.configs.strictTypeChecked,
  vue.configs["flat/recommended"],
  {
    languageOptions: {
      parserOptions: {
        parser: ts.parser,
        project: ["./tsconfig.json", "./tsconfig.node.json"],
        extraFileExtensions: [".vue"],
        tsconfigRootDir: import.meta.dirname,
      },
    },
    rules: {
      "vue/block-lang": ["error", { script: { lang: "ts" } }],
      "vue/component-api-style": ["error", ["script-setup"]],
      "vue/no-v-html": "error",
      // The types already say which ones are optional.
      "vue/require-default-prop": "off",
      // docs/design.md: colors, sizes and fonts only through tokens. docs/i18n.md: "start" and "end".
      // This sees classes in the template, not those that a script puts together.
      "vue/no-restricted-class": ["error", `/${fixedSide}/`, `/${ownValue}/`],
      "vue/no-bare-strings-in-template": [
        "error",
        {
          // The name of the product is the same in every language.
          allowlist: [
            "Gopura",
            "(",
            ")",
            "[",
            "]",
            "{",
            "}",
            ".",
            ",",
            ":",
            ";",
            "·",
            "/",
            "-",
            "–",
            "—",
            "+",
            "%",
            "&",
            "#",
            "*",
            "•",
            "…",
          ],
          attributes: {
            "/.+/": [
              "title",
              "alt",
              "placeholder",
              "label",
              "description",
              "text",
              "aria-label",
              "ariaLabel",
              "aria-description",
              "aria-placeholder",
              "aria-roledescription",
              "aria-valuetext",
              "loading-text",
            ],
          },
          directives: ["v-text"],
        },
      ],
      "vue/no-restricted-syntax": [
        "error",
        ...textIn([
          "VElement > VExpressionContainer",
          `VAttribute[directive=true][key.argument.name=${readable}] > VExpressionContainer`,
          ...readableProperty,
        ]),
        ...[fixedSide, ownValue].flatMap((pattern) =>
          [
            `Literal[value=/${pattern}/]`,
            `TemplateElement[value.raw=/${pattern}/]`,
            `Property > Literal.key[value=/${pattern}/]`,
          ].map((node) => ({
            selector: `VAttribute[directive=true][key.argument.name=/^(class|ui)$/] ${node}`,
            message:
              'Use classes with our tokens, and "start" and "end" for the sides.',
          })),
        ),
      ],
      "vue/no-restricted-static-attribute": [
        "error",
        { key: "style", message: "Use classes with our tokens." },
        { key: "fill", value: "/^#/", message: "Use classes with our tokens." },
        {
          key: "stroke",
          value: "/^#/",
          message: "Use classes with our tokens.",
        },
      ],
      "vue/no-restricted-v-bind": [
        "error",
        { argument: "style", message: "Use classes with our tokens." },
        {
          argument: "/^inner-?html$/i",
          message: "HTML from data can run foreign code.",
        },
      ],
      "vue/no-restricted-block": [
        "error",
        { element: "style", message: "Use classes with our tokens." },
      ],
    },
  },
  {
    files: ["src/**"],
    ignores: ["src/api/client.ts"],
    rules: {
      "no-restricted-globals": [
        "error",
        ...["fetch", "XMLHttpRequest", "WebSocket", "EventSource"].map(
          (name) => ({ name, message: onlyClient }),
        ),
      ],
      "no-restricted-properties": [
        "error",
        ...["window", "globalThis", "self"].map((object) => ({
          object,
          property: "fetch",
          message: onlyClient,
        })),
      ],
      "no-restricted-imports": [
        "error",
        { name: "openapi-fetch", message: onlyClient },
      ],
    },
  },
  {
    files: ["src/**"],
    ignores: ["src/api/client.ts", "src/**/*.test.ts"],
    rules: {
      "no-restricted-syntax": [
        "error",
        ...inScripts,
        ...textIn([
          ...readableProperty,
          "AssignmentExpression[left.property.name=/^(title|textContent|innerText|ariaLabel)$/]",
        ]),
      ],
    },
  },
  {
    // This file only has to compile.
    files: ["src/api/client.types.ts"],
    rules: {
      "@typescript-eslint/no-unused-expressions": "off",
      "@typescript-eslint/no-unnecessary-condition": "off",
    },
  },
  prettier,
);
