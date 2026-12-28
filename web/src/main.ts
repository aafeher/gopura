import "./styles/main.css";

import ui from "@nuxt/ui/vue-plugin";
import { createPinia } from "pinia";
import { createApp } from "vue";

import App from "./App.vue";
import { watchConnection } from "./connection";
import { i18n, startLanguage } from "./i18n";
import { router } from "./router";
import { watchSession } from "./session";

watchConnection();
watchSession();
await startLanguage();
const app = createApp(App).use(createPinia()).use(router).use(i18n).use(ui);
// Which page it is decides whether somebody has to sign in.
await router.isReady();
app.mount("#app");
