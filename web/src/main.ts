import "./styles/main.css";

import ui from "@nuxt/ui/vue-plugin";
import { PiniaColada } from "@pinia/colada";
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
const app = createApp(App)
  .use(createPinia())
  // Every question counts as use of the session, so nothing is asked just because the connection is back.
  .use(PiniaColada, { queryOptions: { refetchOnReconnect: false } })
  .use(router)
  .use(i18n)
  .use(ui);
// Which page it is decides whether somebody has to sign in.
await router.isReady();
app.mount("#app");
