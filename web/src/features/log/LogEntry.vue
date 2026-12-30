<script setup lang="ts">
import UIcon from "@nuxt/ui/components/Icon.vue";
import USkeleton from "@nuxt/ui/components/Skeleton.vue";
import { computed } from "vue";
import { useRoute } from "vue-router";

import ItemName from "../../components/ItemName.vue";
import LoadFailed from "../../components/LoadFailed.vue";
import { t, textOf } from "../../i18n";
import { formatNumber, formatTime } from "../../i18n/format";
import { useLogEntry } from "./queries";
import { actionText, fieldText, valueText } from "./texts";

/** Everything that was noted. The page beside the list makes a new one for each. */
const {
  data: entry,
  error,
  refetch,
} = useLogEntry(String(useRoute().params["id"]));
/** What was empty and still is says nothing. */
const changes = computed(() =>
  entry.value?.changes.filter(
    ({ before, after }) => before?.length || after?.length,
  ),
);
</script>

<template>
  <section
    class="max-w-160 rounded-card border border-line bg-surface p-4 rail:p-6"
  >
    <h2
      tabindex="-1"
      data-title
      class="text-18 font-semibold wrap-anywhere outline-none"
    >
      {{ entry ? actionText(entry.action) : t("log.entry") }}
    </h2>
    <LoadFailed
      v-if="error && !entry"
      class="mt-2"
      :error="error"
      @again="refetch()"
    />
    <div v-else-if="!entry" aria-hidden="true" class="mt-6 space-y-5">
      <USkeleton v-for="row in 4" :key="row" class="h-5 w-64" />
    </div>
    <template v-else>
      <dl
        class="mt-4 grid gap-x-6 gap-y-1 rail:grid-cols-3 rail:gap-y-4 [&>dd]:max-rail:mb-3 [&>dd]:rail:col-span-2 [&>dt]:text-muted"
      >
        <dt>{{ t("log.at") }}</dt>
        <dd>{{ formatTime(entry.at) }}</dd>
        <dt>{{ t("log.actor") }}</dt>
        <dd>
          <ItemName
            v-if="entry.actor"
            :id="entry.actor.username"
            :name="entry.actor.displayName"
          />
          <template v-else>{{ t("log.portal") }}</template>
        </dd>
        <template v-if="entry.inPlaceOf">
          <dt>{{ t("log.inPlaceOf") }}</dt>
          <dd>
            <ItemName
              :id="entry.inPlaceOf.username"
              :name="entry.inPlaceOf.displayName"
            />
          </dd>
        </template>
        <template v-if="entry.person">
          <dt>{{ t("log.person") }}</dt>
          <dd>
            <ItemName
              :id="entry.person.username"
              :name="entry.person.displayName"
            />
          </dd>
        </template>
        <template v-if="entry.application">
          <dt>{{ t("log.application") }}</dt>
          <dd class="wrap-anywhere">{{ textOf(entry.application.name) }}</dd>
        </template>
        <template v-if="entry.role">
          <dt>{{ t("log.role") }}</dt>
          <dd class="wrap-anywhere">{{ textOf(entry.role.name) }}</dd>
        </template>
        <template v-for="change in changes" :key="change.field">
          <dt>{{ fieldText(change.field) }}</dt>
          <dd class="wrap-anywhere">
            <template v-if="change.before">
              <span class="block text-muted">{{
                t("log.before", {
                  value: valueText(change.field, change.before),
                })
              }}</span>
              {{
                t("log.after", { value: valueText(change.field, change.after) })
              }}
            </template>
            <template v-else>{{
              valueText(change.field, change.after)
            }}</template>
          </dd>
        </template>
      </dl>
      <div class="mt-6 border-t border-line pt-4 text-12 text-muted">
        <template v-if="entry.position">
          <p>
            {{ t("log.position", { position: formatNumber(entry.position) }) }}
          </p>
          <p class="mt-1 font-mono wrap-anywhere">{{ entry.hash }}</p>
        </template>
        <p v-else class="flex items-start gap-2 text-danger">
          <UIcon
            name="i-lucide-triangle-alert"
            class="mt-0.5 size-4 shrink-0"
          />
          {{ t("log.unchained") }}
        </p>
      </div>
    </template>
  </section>
</template>
