// For ESLint, which does not know the types of Vue files. "vue-tsc" uses the real ones.
declare module "*.vue" {
  import type { DefineComponent } from "vue";

  const component: DefineComponent;
  export default component;
}
