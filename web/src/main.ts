import "./styles/main.css";

import ui from "@nuxt/ui/vue-plugin";
import { createApp } from "vue";

import App from "./App.vue";
import { i18n, startLanguage } from "./i18n";
import { router } from "./router";

await startLanguage();
createApp(App).use(router).use(i18n).use(ui).mount("#app");
