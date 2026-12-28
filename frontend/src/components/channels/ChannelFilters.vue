<!--
  Kind (all, TV, radio) and Origin (all, tuner, IPTV) as two segmented groups:
  the one component of the bouquet, the edit mode and the finder
  (docs/PLAN_CHANNEL_LIST.md, section 3).
-->
<template>
  <div class="flex flex-wrap items-center gap-x-4 gap-y-2 text-[13.5px]">
    <!-- On a phone the three groups fold under one button (it says how many are set) -->
    <button
      type="button"
      class="hidden rounded-sm border border-line px-3 py-1.5 text-text below-sm:inline-block below-sm:min-h-11"
      :aria-expanded="expanded"
      data-test="filters-toggle"
      @click="expanded = !expanded"
    >
      {{ t("channels.filter.show")
      }}<span
        v-if="activeCount"
        class="ms-1.5 rounded-full bg-accent px-1.5 text-[12px] text-bg"
        >{{ activeCount }}</span
      >
    </button>
    <div :class="expanded ? 'contents' : 'contents below-sm:hidden'">
      <div
        class="flex items-center gap-2"
        role="group"
        :aria-label="t('channels.filter.kind')"
      >
        <span class="text-faint" aria-hidden="true">{{
          t("channels.filter.kind")
        }}</span>
        <div class="flex gap-1 rounded-sm bg-field p-1">
          <button
            v-for="k in KINDS"
            :key="k"
            type="button"
            class="rounded-sm px-3 py-1"
            :class="
              kind === k ? 'bg-tile text-text' : 'text-muted hover:text-text'
            "
            :aria-pressed="kind === k"
            @click="emit('update:kind', k)"
          >
            {{ t(`channels.filter.kindOption.${k}`) }}
          </button>
        </div>
      </div>
      <div
        class="flex items-center gap-2"
        role="group"
        :aria-label="t('channels.filter.origin')"
      >
        <span class="text-faint" aria-hidden="true">{{
          t("channels.filter.origin")
        }}</span>
        <div class="flex gap-1 rounded-sm bg-field p-1">
          <button
            v-for="o in ORIGINS"
            :key="o"
            type="button"
            class="rounded-sm px-3 py-1"
            :class="
              origin === o ? 'bg-tile text-text' : 'text-muted hover:text-text'
            "
            :aria-pressed="origin === o"
            :title="o === 'iptv' ? t('channels.filter.iptvTip') : undefined"
            @click="emit('update:origin', o)"
          >
            {{ t(`channels.filter.originOption.${o}`) }}
          </button>
        </div>
      </div>
      <div
        v-if="access !== undefined"
        class="flex items-center gap-2"
        role="group"
        :aria-label="t('channels.filter.access')"
        data-test="access-filter"
      >
        <span class="text-faint" aria-hidden="true">{{
          t("channels.filter.access")
        }}</span>
        <div class="flex gap-1 rounded-sm bg-field p-1">
          <button
            v-for="a in ACCESS"
            :key="a"
            type="button"
            class="rounded-sm px-3 py-1"
            :class="
              access === a ? 'bg-tile text-text' : 'text-muted hover:text-text'
            "
            :aria-pressed="access === a"
            :title="a === 'all' ? undefined : t('channels.filter.accessTip')"
            @click="emit('update:access', a)"
          >
            {{ t(`channels.filter.accessOption.${a}`) }}
          </button>
        </div>
        <span
          v-if="accessUnknown"
          class="text-[12.5px] text-faint"
          data-test="access-unknown"
          >{{ t("channels.filter.accessUnknown") }}</span
        >
      </div>
    </div>
    <slot />
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from "vue";
import { useI18n } from "vue-i18n";
import type {
  AccessFilter,
  KindFilter,
  OriginFilter,
} from "@/lib/channelFilters";

// access: only where the screen has the third filter; accessUnknown says the box did not tell which channels are encrypted.
const props = defineProps<{
  kind: KindFilter;
  origin: OriginFilter;
  access?: AccessFilter;
  accessUnknown?: boolean;
}>();
const emit = defineEmits<{
  "update:kind": [KindFilter];
  "update:origin": [OriginFilter];
  "update:access": [AccessFilter];
}>();
const ACCESS: AccessFilter[] = ["all", "free", "pay"];
const { t } = useI18n();
const expanded = ref(false);
const activeCount = computed(
  () =>
    (props.kind !== "all" ? 1 : 0) +
    (props.origin !== "all" ? 1 : 0) +
    (props.access && props.access !== "all" ? 1 : 0),
);
const KINDS: KindFilter[] = ["all", "tv", "radio"];
const ORIGINS: OriginFilter[] = ["all", "tuner", "iptv"];
</script>
