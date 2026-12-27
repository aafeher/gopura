import "./styles/main.css";

import ui from "@nuxt/ui/vue-plugin";
import { createPinia } from "pinia";
import { createApp } from "vue";

import App from "./App.vue";
import { watchConnection } from "./connection";
import { i18n, startLanguage } from "./i18n";
import { router } from "./router";

watchConnection();
await startLanguage();
createApp(App).use(createPinia()).use(router).use(i18n).use(ui).mount("#app");
