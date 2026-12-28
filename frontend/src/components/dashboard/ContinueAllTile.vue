<!--
  Start page tile "Continue watching": the started films and next episodes of
  every server (a row of covers) and, under them, the recordings the box's
  player stopped half-way — two tiles before. The two parts stay quiet when
  they have nothing; one line says so when both have none.
-->
<template>
  <div>
    <LibraryContinueTile ref="serverTile" quiet @count="serverCount = $event" @failed="serverFailed = $event" />
    <div v-show="recordingCount > 0" :class="serverCount > 0 ? 'mt-3 border-t border-line-soft pt-3' : ''">
      <ContinueTile ref="recordingTile" quiet @count="recordingCount = $event" @failed="recordingFailed = $event" />
    </div>
    <!-- A failed read is not "nothing": what loaded stays above, the failed part says so and can be asked again. -->
    <p v-if="serverFailed" class="mt-2 text-[13px] text-faint" data-test="continue-failed-library">
      {{ t('dashboard.continueAll.failedLibrary') }}
      <button type="button" class="text-accent hover:underline" @click="serverTile?.reload()">{{ t('common.retry') }}</button>
    </p>
    <p v-if="recordingFailed" class="mt-2 text-[13px] text-faint" data-test="continue-failed-recordings">
      {{ t('dashboard.continueAll.failedRecordings') }}
      <button type="button" class="text-accent hover:underline" @click="recordingTile?.reload()">{{ t('common.retry') }}</button>
    </p>
    <p v-if="serverCount === 0 && recordingCount === 0 && !serverFailed && !recordingFailed" class="text-[13px] text-faint" data-test="continue-empty">
      {{ t('dashboard.continueAll.empty') }}
      <RouterLink to="/library" class="text-accent hover:underline">{{ t('dashboard.continueAll.open') }}</RouterLink>
    </p>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import ContinueTile from './ContinueTile.vue'
import LibraryContinueTile from './LibraryContinueTile.vue'

const { t } = useI18n()
// -1 until a part has answered, so "nothing" is not said while it loads.
const serverCount = ref(-1)
const recordingCount = ref(-1)
const serverFailed = ref(false)
const recordingFailed = ref(false)
const serverTile = ref<InstanceType<typeof LibraryContinueTile> | null>(null)
const recordingTile = ref<InstanceType<typeof ContinueTile> | null>(null)
</script>
