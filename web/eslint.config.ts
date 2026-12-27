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
      // docs/design.md: colors, sizes and fonts only through tokens. docs/i18n.md: "start" and "end".
      // This sees classes in the template, not those that a script puts together.
      "vue/no-restricted-class": ["error", `/${fixedSide}/`, `/${ownValue}/`],
      "vue/no-restricted-syntax": [
        "error",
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
      "no-restricted-syntax": [
        "error",
        {
          selector: "ImportExpression[source.value='openapi-fetch']",
          message: onlyClient,
        },
        {
          selector:
            "AssignmentExpression > MemberExpression.left[property.name=/^(inner|outer)HTML$/]",
          message: "HTML from data can run foreign code.",
        },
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
